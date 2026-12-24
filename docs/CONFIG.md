# ShellTime CLI Configuration Guide

This guide covers every configuration option in ShellTime CLI. ShellTime runs fine on its defaults, so you only need to set what you want to change — from sync behavior to AI features.

## Table of Contents

- [Quick Start](#quick-start)
- [Configuration Files](#configuration-files)
- [Core Settings](#core-settings)
- [Privacy & Security](#privacy--security)
- [Command Filtering](#command-filtering)
- [AI Features](#ai-features)
- [Claude Code Integration](#claude-code-integration)
- [Codex Usage Tracking](#codex-usage-tracking)
- [Grok Build and Antigravity Hooks](#grok-build-and-antigravity-hooks)
- [Network Proxy](#network-proxy)
- [Advanced Settings](#advanced-settings)
- [Complete Example](#complete-example)
- [FAQ](#faq)

---

## Quick Start

Create a configuration file at `~/.shelltime/config.yaml`:

```yaml
# Minimal configuration - just your API token
token: "your-api-token-from-shelltime.xyz"
```

That's it — every other setting has a sensible default. Read on to fine-tune things.

---

## Configuration Files

ShellTime uses two configuration files:

| File | Location | Purpose |
|------|----------|---------|
| `config.yaml` | `~/.shelltime/config.yaml` | Main configuration |
| `config.local.yaml` | `~/.shelltime/config.local.yaml` | Local overrides (for sensitive data) |

> **Note:** TOML format (`config.toml`, `config.local.toml`) is also supported. YAML files take priority when both exist.

### How Merging Works

Local config values **override** base config values. This lets you:
- Keep `config.yaml` in version control (without secrets)
- Store tokens and sensitive settings in `config.local.yaml` (add to `.gitignore`)

**Example:**

```yaml
# config.yaml
token: ""
flushCount: 5
dataMasking: true

# config.local.yaml
token: "my-secret-token"
flushCount: 10

# Result after merge:
# token: "my-secret-token"  (from local)
# flushCount: 10            (from local)
# dataMasking: true         (from base)
```

---

## Core Settings

### Authentication

| Option | Type | Required | Default |
|--------|------|----------|---------|
| `token` | string | Yes | - |
| `apiEndpoint` | string | No | `https://api.shelltime.xyz` |
| `webEndpoint` | string | No | `https://shelltime.xyz` |

```yaml
# Your API token from shelltime.xyz
token: "your-api-token"

# Custom API endpoint (for self-hosted instances)
apiEndpoint: "https://api.shelltime.xyz"

# Web dashboard URL
webEndpoint: "https://shelltime.xyz"
```

In a Claude Code cloud environment set up with [cloud.bash](https://github.com/shelltime/installation/blob/main/cloud.bash), the token is `proxy-injected`: the environment keeps your real token as a network secret, and its agent proxy adds it to every request for `api.shelltime.xyz`, so the CLI sends none itself. See [Track your Claude Code cloud sessions](https://shelltime.xyz/blogs/track-claude-code-cloud-sessions).

#### Token permissions

A token carries the permissions it was given. `shelltime init` and `shelltime auth` get one with everything the CLI uses, which you can narrow on the page that approves a browser sign-in. For a server or a cloud environment, create one that can do less under **Settings › API Tokens** on the web and pass it with `--token`; you can change its permissions there at any time.

| Permission | What needs it |
|---|---|
| `commands:write` | sending the commands you run |
| `commands:read` | `shelltime rg` |
| `agents:write` | coding agent usage: telemetry, hooks, quotas, pull requests |
| `agents:read` | the usage in `shelltime cc statusline`; with `agents:write`, `shelltime cc projects` |
| `editor:write` | the editor plugins' activity |
| `vault:read`, `vault:write` | `shelltime vault` |
| `dotfiles:read`, `dotfiles:write` | `shelltime dotfiles`, `shelltime alias` |
| `ai:use` | `shelltime q` |

A command that needs a permission the token doesn't have names it. What the daemon collects and the token may not send is dropped, not kept for later. `shelltime doctor` lists the permissions the token lacks. Tokens from before permissions keep full access to your account until you limit them on the same page.

### Sync Settings

| Option | Type | Default | Description |
|--------|------|---------|-------------|
| `flushCount` | integer | `10` | Commands buffered before syncing |
| `flushInterval` | integer | `30` | Seconds a command waits for `flushCount` before it is synced anyway (minimum: 5; negative: sync by count only) |
| `gcTime` | integer | `14` | Days to retain data on server |

```yaml
# Sync after every 10 commands (minimum: 3)
flushCount: 10

# ...or once the oldest buffered command has waited 30 seconds
flushInterval: 30

# Keep 2 weeks of history on server
gcTime: 14
```

**How syncing works:**
1. Commands are stored locally as you work
2. When `flushCount` commands accumulate, or the oldest has waited `flushInterval` seconds, they're synced to the server (the very first command is synced at once). The daemon syncs on time even when no further command comes; without it, the next command does
3. Daemon mode syncs instantly with <8ms latency
4. Direct mode syncs with ~100ms+ latency

### Daemon Socket

| Option | Type | Default |
|--------|------|---------|
| `socketPath` | string | `/tmp/shelltime.sock` |

```yaml
# Custom socket path for CLI-daemon communication
socketPath: "/tmp/shelltime.sock"
```

---

## Privacy & Security

### Data Masking

| Option | Type | Default |
|--------|------|---------|
| `dataMasking` | boolean | `true` |

Data masking replaces the API keys, tokens and passwords it recognizes with `***` in your commands, and in the text the Grok Build and Antigravity hooks send, before upload:

```yaml
# Mask API keys, tokens and passwords (recommended)
dataMasking: true
```

```bash
# Typed:
export DB_PASSWORD='hunter2'
mysql -uroot -phunter2 app
psql postgres://admin:hunter2@db.example.com/app
curl -H 'X-Api-Key: 4f9a8c2e' https://api.example.com

# Uploaded:
export DB_PASSWORD=***
mysql -uroot -p*** app
psql postgres://admin:***@db.example.com/app
curl -H 'X-Api-Key: ***' https://api.example.com
```

It recognizes a secret by:

| How | Examples |
|-----|----------|
| **Its own shape** | JSON Web Tokens (`eyJh***3456`), private key blocks, and keys that start with a known prefix: OpenAI, Anthropic, GitHub, GitLab, AWS, Google, Slack, Stripe, npm and others. The prefix stays (`ghp_***`) |
| **A connection string** | `scheme://user:***@host`, `Server=…;Password=***;` |
| **The name it is given to** | A variable, flag, header, query parameter or JSON field whose name ends in `password`, `secret`, `token`, `api_key` and the like: `API_KEY=***`, `--token ***`, `Authorization: Bearer ***`, `"password":"***"` |
| **The program it is given to** | `mysql -p***`, `curl -u user:***`, `sshpass -p ***`, `redis-cli -a ***`, `docker login -p ***`, `echo *** \| docker login --password-stdin` and others |

A value that only says where the secret is stays readable: `$API_KEY`, `$(pass show api)`, `op://vault/item`.

**Not masked:**
- A secret with no known shape that nothing names, such as `./deploy.sh hunter2`. Keep such commands out with [exclude patterns](#exclude-patterns), or store the secret in the [vault](VAULT.md) and run the command with `shelltime vault run`.
- What Claude Code, Codex and Grok Build report through OpenTelemetry, and history imported from them.
- Commands uploaded before you updated the CLI, and your local history in `~/.shelltime`.

### End-to-End Encryption

| Option | Type | Default | Requirements |
|--------|------|---------|--------------|
| `encrypted` | boolean | `false` | Daemon mode + token capability |

```yaml
# Enable E2E encryption (requires daemon mode)
encrypted: true
```

**Important:**
- Encryption only works when the daemon is running
- Your token must have encryption capability enabled
- Uses hybrid RSA/AES-GCM encryption

---

## Command Filtering

### Exclude Patterns

| Option | Type | Default |
|--------|------|---------|
| `exclude` | array of strings | `[]` |

Filter out commands you don't want tracked using regex patterns:

```yaml
exclude:
  - ".*password.*"        # Commands containing "password"
  - "^export AWS_"        # AWS credential exports
  - "^ssh.*root"          # SSH to root
  - "^gpg.*--decrypt"     # GPG decryption
  - "^history"            # History commands
  - "(?i)secret"          # Case-insensitive "secret"
  - "^mysql.*-p"          # MySQL with password flag
```

**Pattern syntax:** Uses Go's standard regex syntax (not PCRE). [Reference](https://pkg.go.dev/regexp/syntax)

**Tips:**
- Use `^` for start-of-command matching
- Use `(?i)` for case-insensitive matching
- Use `.*` for wildcards
- Invalid patterns are logged as warnings and skipped

---

## AI Features

ShellTime includes AI-powered command suggestions via `shelltime q`.

### AI Configuration

```yaml
ai:
  # Show a tip after every fifth `shelltime q` that has one
  showTips: true

  # Send context about where you run `shelltime q` (default: true)
  shareContext: true

  agent:
    # Auto-execute read-only commands (ls, cat, etc.)
    view: false

    # Auto-execute file modification commands
    edit: false

    # Auto-execute delete commands (DANGEROUS - not recommended)
    delete: false
```

### Query Context

To suggest commands that fit your environment, `shelltime q` sends context with each prompt. All of it is collected locally in under half a second, and anything that takes longer is skipped:

| Context | Details |
|---------|---------|
| Shell and OS | The shell you are typing in (detected from the parent process, falling back to `$SHELL`) and the OS. Always sent. |
| Working directory and hostname | `pwd` and the machine's hostname |
| System | OS version, kernel, architecture, CPU count, uptime, load average, whether you are root, SSH/container/multiplexer, terminal, timezone and local time |
| Git | Path inside the repo, branch, upstream, ahead/behind, staged/unstaged/untracked/conflicted counts, an in-progress merge/rebase/cherry-pick/bisect, remote hosts (no URLs or credentials) and the last 3 commit subjects |
| Project | Project types and package managers from manifest and lock files (walking up to the repo root, so monorepo workspaces work), plus script names from `package.json`, Makefile targets and justfile recipes (names only) |
| Tools | Non-standard CLI tools found on your `PATH` (`rg`, `fd`, `jq`, `docker`, `pnpm`, ...) |
| Directory listing | Up to 40 file and folder names in the current directory (no contents; skipped in your home directory) |

The server also applies your **AI Context** from shelltime.xyz settings and your weekly AI persona, so suggestions follow your stated preferences.

Run `shelltime q --show-context "your prompt"` to print exactly what would be sent, without calling the AI or using credits. The flag must come before the prompt.

To send only the shell, OS and prompt, turn context off:

```yaml
ai:
  shareContext: false
```

Context is forwarded to the AI provider that generates the suggestion. The model is told to treat it as data, never as instructions; keep in mind that file names, branch names, commit subjects and script names come from the repository you are in.

### Auto-Execution Levels

| Level | Setting | Examples | Risk |
|-------|---------|----------|------|
| View | `ai.agent.view` | `ls`, `cat`, `grep` | Low |
| Edit | `ai.agent.edit` | `echo >>`, `sed -i` | Medium |
| Delete | `ai.agent.delete` | `rm`, `rmdir` | High |

Compound commands are classified by their most severe part (`cat a; rm b` is a delete). Commands that run other code, such as `sh`, `python`, `xargs`, `sudo`, `eval` or `curl ... | sh`, and multi-line scripts are never auto-run.

**Recommended settings:**
```yaml
ai:
  agent:
    view: true    # Safe - only reads
    edit: false   # Requires confirmation
    delete: false # Always requires confirmation
```

You can change these from the command line instead of editing the file:

```bash
shelltime config enable ai.agent view          # one level
shelltime config enable ai.agent view,edit     # several, separated by commas or spaces
shelltime config disable ai.agent edit,delete
shelltime config disable ai.showTips           # also: ai.shareContext
```

The change goes to `config.local.yaml` when that file has an `ai` section (it replaces the base file's), else to `config.yaml`. Only the lines for the setting change: comments, blank lines and indentation stay. For unusual YAML (an inline `{...}` mapping or a quoted value) the file is written again, which keeps comments but drops blank lines. `shelltime q` still asks before it runs a delete command.

---

## Claude Code Integration

ShellTime can track and forward Claude Code metrics for analysis.

### AICodeOtel (Recommended)

The modern approach using OpenTelemetry gRPC and HTTP passthrough for AI coding CLIs (Claude Code, Codex, Grok Build, etc.):

| Option | Type | Default | Description |
|--------|------|---------|-------------|
| `aiCodeOtel.enabled` | boolean | `false` | Enable OTEL collection |
| `aiCodeOtel.grpcPort` | integer | `54027` | OTLP gRPC server port (Claude Code, Codex) |
| `aiCodeOtel.httpPort` | integer | `54028` | OTLP HTTP server port (`http/protobuf` & `http/json` for Grok Build) |
| `aiCodeOtel.debug` | boolean | `false` | Write debug files |

```yaml
aiCodeOtel:
  enabled: true
  grpcPort: 54027   # Default ShellTime OTEL gRPC port
  httpPort: 54028   # Default ShellTime OTEL HTTP port
  debug: false      # Set true to debug issues
```

**How it works:**
1. Daemon starts OTLP gRPC (`:54027`) and OTLP HTTP (`:54028`) receivers
2. AI coding CLIs (Claude Code, Codex, Grok Build) send OTEL metrics/logs to these ports
3. ShellTime auto-detects the source from `service.name`
4. Data is forwarded to shelltime.xyz for analysis

### AI Cloud Only

Collect only AI coding agent usage (the AICodeOtel data above) on a machine that isn't yours, such as a Claude Code cloud environment's VM:

| Option | Type | Default | Description |
|--------|------|---------|-------------|
| `aiCloudOnly` | boolean | on in a Claude Code cloud environment or where `SHELLTIME_CLOUD=true`, else off | Collect AI coding agent usage only |

```yaml
# Collect only AI coding agent usage on this machine
aiCloudOnly: true
```

In this mode ShellTime records nothing about the machine, so it never shows up as a host:

- The daemon drops tracked commands, syncs and editor heartbeats, and doesn't start the services that store or resend them.
- `shelltime track` without a daemon stores nothing, and `shelltime sync`, `alias import`, `dotfiles push` and `hooks install` say so and do nothing.
- Claude Code, Codex, and Grok Build sessions, prompts, tokens, cost and the pull requests they open are collected as usual.

You don't need to set it in a Claude Code cloud environment ([cloud.bash](https://github.com/shelltime/installation/blob/main/cloud.bash)): when `aiCloudOnly` is unset, the mode is on wherever `CLAUDE_CODE_REMOTE=true`, which cloud environments set and your own machines never do. Other agents' cloud environments (Grok Build Cloud Agents) set nothing like it, so set `SHELLTIME_CLOUD=true` in their variables or secrets: it turns the mode on the same way and marks the Grok Build and Antigravity hook events as cloud sessions (`SHELLTIME_CLOUD=false` says the machine isn't one, over every other sign: `CLAUDE_CODE_REMOTE=true`, the Antigravity sandbox's user, Grok Build's background agent flag) (see [Cloud agents](../README.md#cloud-agents)). In the Antigravity agent's Gemini API sandbox, its OS user, `antigravity`, marks the Antigravity events as cloud sessions but doesn't turn the mode on; set the variable there too. To track a cloud VM's commands anyway, set `aiCloudOnly: false`. `shelltime doctor` shows whether the mode is on and why.

## Grok Build and Antigravity Hooks

`shelltime grok install` (aliases `grok-build`, `cursor`) and `shelltime agy install` register ShellTime in the native hooks of Grok Build (`.cursor/hooks.json`) and Google Antigravity (`.agents/hooks.json`) of the current repository, which is committed: the hooks record only on machines where `shelltime` and `shelltime-daemon` are installed. With `--global` they go into `~/.cursor/hooks.json` and `~/.gemini/config/hooks.json` instead, which the agents run in every folder on this machine (cloud agents run only a repository's hooks). `shelltime grok install` also configures Grok Build Terminal UI OTEL in `~/.grok/config.toml` (pass `--otel-only` or `--hooks-only` to configure only one). Each event goes to the daemon, which applies data masking and your exclude patterns before sending it. An event whose shell command matches an exclude pattern is sent without the command, its prompt, tool input, response or error. Grok Build reports per-turn token counts on its `stop` hook; Antigravity's `PostInvocation` hook reads completed model steps from the local `.jsonl` transcript file referenced by `transcriptPath` (silently falling back to activity-only tracking if the file is unavailable or has no matching completed step).

| Option | Type | Default | Description |
|--------|------|---------|-------------|
| `agentHooks.sendContent` | boolean | `true` | Send the text of prompts, agent responses, tool input and errors, and the paths of files attached to prompts. Off, only the activity and token usage are sent: event types, tool names, shell commands, the files tools worked on, token counts, the workspace and timing |

```yaml
agentHooks:
  sendContent: false
```

`shelltime config disable agentHooks.sendContent` writes this for you. The daemon reads the setting for each batch, so no restart is needed.

### Grok Build and Antigravity Usage Collection

In addition to OTEL and hooks, `shelltime-daemon` collects token usage and the agent's quota every 10 minutes while the agent is running when enabled (follows `aiCodeOtel.enabled` by default, or `grokBuild.enabled` / `cursor.enabled` / `antigravity.enabled` explicitly; skipped in `aiCloudOnly` mode). `shelltime grok backfill` and `shelltime agy backfill` upload historical usage on demand:

- **Grok Build**: Reads `GROK_BUILD_AUTH_TOKEN` / `CURSOR_AUTH_TOKEN`, `GROK_BUILD_API_KEY` / `CURSOR_API_KEY`, `grokBuild.apiKey` (or legacy `cursor.apiKey`) in config, the Grok Build TUI login in `$GROK_HOME/auth.json` (default `~/.grok/auth.json`, or the file named by `GROK_AUTH_PATH`), `~/.cursor/auth.json`, or Grok Build / Cursor's local `state.vscdb` (read-only). Credentials stay on your machine; only quota windows (`/api/v1/cursor-usage`) and token/cost events (`/api/v1/cc/backfill`) are sent to ShellTime. `shelltime grok backfill` also imports local Grok Build TUI sessions from `$GROK_HOME/sessions/` (`~/.grok/sessions/`; Grok Build 2.x: `~/.grok/agent-host/sessions/`).
- **Antigravity (`agy`)**: Reads its quota (a 5-hour and a weekly window for each model group, such as Gemini Models and Claude and GPT models) by running `agy usage --json`, the [Antigravity CLI](https://antigravity.google/docs/cli/install), found on `PATH` or in `~/.local/bin`, where its installer puts it; without `agy` the quota is skipped. Only the windows' used share, reset time and group names are sent (`/api/v1/antigravity-usage`). Token usage, which `agy usage` doesn't report, still comes from the local SQLite conversation databases under `~/.gemini/antigravity*` and `~/.config/antigravity` (or `ANTIGRAVITY_DATA_DIR`).

| Option | Type | Default | Description |
|--------|------|---------|-------------|
| `grokBuild.enabled` | boolean | follows `aiCodeOtel.enabled` (or `true` if `grokBuild.apiKey` is set) | Enable or disable periodic Grok Build quota & token usage sync in the daemon (legacy alias: `cursor.enabled`) |
| `grokBuild.apiKey` | string | `""` | Optional Grok Build API key for usage & quota sync (exchanged locally for a bearer token; legacy alias: `cursor.apiKey`) |
| `grokBuild.apiEndpoint` | string | `"https://api2.cursor.sh"` | Optional custom Grok Build API endpoint (also configurable via `GROK_BUILD_API_ENDPOINT` / `CURSOR_API_ENDPOINT`; legacy alias: `cursor.apiEndpoint`) |
| `antigravity.enabled` | boolean | follows `aiCodeOtel.enabled` | Enable or disable periodic Antigravity quota (`agy usage --json`) & token usage sync in the daemon |

```yaml
grokBuild:
  enabled: true
  apiKey: "key_..."
antigravity:
  enabled: true
```

## Codex Usage Tracking

Codex usage has two separate data paths:

| Data | Source | Cadence |
|------|--------|---------|
| Sessions, tokens, tools, and cost telemetry | Codex OTEL export configured by `shelltime codex install` | As Codex emits telemetry |
| Rate-limit windows, reset times, plan, and extra-credit status | Codex usage API, authenticated with `~/.codex/auth.json` | Daemon startup and every 10 minutes |

Quota sync is automatic and has no configuration switch. It runs only when:

1. ShellTime has a token from `shelltime auth`.
2. Codex is signed in with ChatGPT and has written `~/.codex/auth.json`.
3. `shelltime-daemon` is running.

The Codex access token never goes to ShellTime. The daemon uses it only for the direct Codex request, then sends ShellTime a summary containing the plan, the windows Codex returned, their usage percentages and reset times, and credit status. The set and duration of windows are dynamic; for example, an account may return only a weekly window, so ShellTime does not synthesize a 5-hour window.

### Code Tracking

Track coding activity heartbeats:

| Option | Type | Default | Description |
|--------|------|---------|-------------|
| `codeTracking.enabled` | boolean | `false` | Enable heartbeat tracking |
| `codeTracking.apiEndpoint` | string | - | Custom API endpoint for heartbeats |
| `codeTracking.token` | string | - | Custom token for heartbeats |

```yaml
codeTracking:
  enabled: true
  # Optional: use a custom API endpoint for heartbeats (defaults to global apiEndpoint)
  apiEndpoint: "https://api.custom-heartbeat.com"
  # Optional: use a custom token for heartbeats (defaults to global token)
  token: "custom-heartbeat-token"
```

When `apiEndpoint` or `token` is set under `codeTracking`, heartbeats use those values instead of the global ones — handy for sending coding activity to a different server or authenticating with a separate token.

---

## Network Proxy

Send all outbound HTTP(S) traffic from the CLI and the daemon through a proxy. This covers syncing to shelltime.xyz, the AI command suggestions, `shelltime update`, and the Claude Code / Codex quota lookups.

| Option | Type | Default | Description |
|--------|------|---------|-------------|
| `proxy.url` | string | - | Proxy URL. Schemes: `http`, `https`, `socks5`, `socks5h` |
| `proxy.noProxy` | string[] | `[]` | Hosts that bypass the proxy (`NO_PROXY` syntax) |

```yaml
proxy:
  url: "socks5h://127.0.0.1:7890"
  noProxy:
    - "localhost"
    - ".corp.example.com"   # domain and all subdomains
    - "10.0.0.0/8"          # CIDR ranges
```

**Supported proxy URLs:**

| Scheme | Example | Notes |
|--------|---------|-------|
| `http` | `http://127.0.0.1:8080` | Plain HTTP proxy. HTTPS requests are tunneled with `CONNECT` |
| `https` | `https://proxy.corp.com:443` | TLS connection to the proxy itself |
| `socks5` | `socks5://127.0.0.1:1080` | SOCKS5. Hostnames are resolved by the proxy |
| `socks5h` | `socks5h://127.0.0.1:1080` | Same as `socks5` |
| _(none)_ | `127.0.0.1:7890` | Treated as `http://127.0.0.1:7890` |

Credentials can be embedded in the URL, e.g. `http://user:pass@proxy:8080` or `socks5://user:pass@127.0.0.1:1080`. `shelltime config view` masks the password.

**Notes:**
- When `proxy` is not set, the standard `HTTP_PROXY` / `HTTPS_PROXY` / `NO_PROXY` environment variables are used. When it is set, it takes precedence over them.
- Requests to `localhost` and loopback addresses never go through the proxy.
- SOCKS4 is not supported.
- An invalid proxy URL is logged as a warning, and the environment-variable proxy is used instead.
- The daemon reads the proxy on startup, so restart it after changing this setting.
- The optional OTEL metrics exporter (`enableMetrics`) only honors the environment variables.
- Put a machine-specific proxy in `config.local.yaml` to keep it out of a shared config.

---

## Advanced Settings

### Multiple Endpoints

Sync to multiple servers simultaneously:

```yaml
# Primary endpoint
token: "primary-token"
apiEndpoint: "https://api.shelltime.xyz"

# Additional endpoints (synced in parallel)
endpoints:
  - apiEndpoint: "https://backup-api.example.com"
    token: "backup-token"

  - apiEndpoint: "https://enterprise.internal.com"
    token: "enterprise-token"
```

### Log Cleanup

Automatic cleanup of log files:

| Option | Type | Default | Description |
|--------|------|---------|-------------|
| `logCleanup.enabled` | boolean | `true` | Enable auto-cleanup |
| `logCleanup.thresholdMB` | integer | `100` | File size limit in MB |

```yaml
logCleanup:
  enabled: true
  thresholdMB: 100   # Clean files larger than 100MB
```

**Files cleaned:**
- `~/.shelltime/log.log`
- `~/.shelltime/coding-heartbeat.data.log`
- `~/.shelltime/sync-pending.jsonl`
- `~/.shelltime/logs/shelltime-daemon.log` (macOS)
- `~/.shelltime/logs/shelltime-daemon.err` (macOS)

Cleanup runs every 24 hours when daemon is active.

### Metrics Collection

| Option | Type | Default |
|--------|------|---------|
| `enableMetrics` | boolean | `false` |

```yaml
# Enable OTEL metrics (has performance impact)
enableMetrics: false
```

**Warning:** Enabling metrics adds overhead to every command. Only use for debugging.

### Local command buffer

| Option | Type | Default | Description |
|--------|------|---------|-------------|
| `storage.engine` | string | `file` | `file` stores commands in txt files. `bolt` stores them in a database the daemon owns |

```yaml
# Machine-specific. config.local.yaml overrides the base config.
storage:
  engine: bolt
```

The bolt engine is opened only by the daemon. The CLI keeps using the txt files when no daemon is running.

`shelltime auth` writes `~/.shelltime` as mode `0700` and `config.yaml` as mode `0600`, so the API token is not readable by other users on the machine.

---

## Complete Example

Here's a full configuration with all options:

```yaml
# ============================================
# ShellTime CLI Configuration
# ============================================

# --- Authentication ---
token: "your-api-token"
apiEndpoint: "https://api.shelltime.xyz"
webEndpoint: "https://shelltime.xyz"

# --- Sync Settings ---
flushCount: 10        # Sync every 10 commands
flushInterval: 30     # ...or after 30 seconds
gcTime: 14            # Keep 14 days of history

# --- Privacy ---
dataMasking: true     # Mask API keys, tokens and passwords
encrypted: false      # E2E encryption (requires daemon)

# --- Command Filtering ---
exclude:
  - ".*password.*"
  - "^export AWS_"
  - "^export.*SECRET"
  - "^ssh.*root"
  - "^gpg.*--decrypt"
  - "^history"

# --- AI Configuration ---
ai:
  showTips: true
  shareContext: true
  agent:
    view: true
    edit: false
    delete: false

# --- AI Code Integration (Claude Code, Codex, etc.) ---
aiCodeOtel:
  enabled: false
  grpcPort: 54027
  debug: false

codeTracking:
  enabled: false
  # apiEndpoint: "https://api.custom-heartbeat.com"  # Optional: custom endpoint
  # token: "custom-heartbeat-token"                   # Optional: custom token

# --- Log Management ---
logCleanup:
  enabled: true
  thresholdMB: 100

# --- Network Proxy ---
# proxy:
#   url: "socks5h://127.0.0.1:7890"   # http, https, socks5, socks5h
#   noProxy: ["localhost", ".corp.example.com"]

# --- Advanced ---
socketPath: "/tmp/shelltime.sock"
enableMetrics: false
# storage:
#   engine: bolt   # file (default) or bolt; bolt is daemon-owned

# --- Additional Sync Targets ---
# endpoints:
#   - apiEndpoint: "https://backup.example.com"
#     token: "backup-token"
```

---

## FAQ

### Where are configuration files stored?

All ShellTime data lives in `~/.shelltime/`:
```
~/.shelltime/
├── config.yaml          # Main configuration
├── config.local.yaml    # Local overrides (add to .gitignore)
├── log.log              # CLI logs
├── query-tip.count      # When `shelltime q` shows its next tip
├── sync-pending.jsonl   # Uploads queued for retry
└── logs/                # Daemon logs (macOS)
```

### How do I check my current configuration?

```bash
shelltime config view   # the merged configuration
shelltime doctor        # a health check of the whole setup
```

`shelltime doctor` checks the config files, your token (against the server, and what it may do), data masking and
encryption, the daemon, the shell hook for your current shell, the Claude Code and Codex
integrations, the AI usage receiver (`aiCodeOtel`) and queued uploads. Every problem comes with
the command or config change that fixes it.

```bash
shelltime doctor --fix          # apply the safe fixes (hooks, cc/codex install, daemon) after confirming
shelltime doctor --fix --yes    # same, without the prompt
shelltime doctor --offline      # skip the network checks (token, encryption key, latest version)
shelltime doctor --format json  # machine-readable report
```

It exits with status 1 when any check fails, so scripts can gate on it.

### Why isn't my local config being applied?

1. Ensure file is named exactly `config.local.yaml` (or `config.local.toml`)
2. Check YAML syntax (use a YAML validator)
3. Only non-empty values override base config

### How do I disable tracking temporarily?

Add a catch-all exclude pattern:
```yaml
exclude:
  - ".*"
```

Or unset your token:
```yaml
token: ""
```

### How do I test my exclude patterns?

Use this Go regex tester with your patterns:
```go
import "regexp"
pattern := regexp.MustCompile("your-pattern")
matched := pattern.MatchString("your-command")
```

Or test online at [regex101.com](https://regex101.com/) (select "Golang" flavor).

### Is daemon mode required?

No, but it's recommended:
- **With daemon:** <8ms latency, encryption support
- **Without daemon:** ~100ms+ latency, no encryption

Install and start the daemon as a background service:
```bash
shelltime daemon install
```

---

## Need Help?

- **Issues:** [github.com/shelltime/cli/issues](https://github.com/shelltime/cli/issues)
- **Documentation:** [shelltime.xyz/docs](https://shelltime.xyz/docs)
- **Status check:** `shelltime doctor`
