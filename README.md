# ShellTime CLI

[![codecov](https://codecov.io/gh/shelltime/cli/graph/badge.svg?token=N09WIJHNI2)](https://codecov.io/gh/shelltime/cli)
[![shelltime](https://api.shelltime.xyz/badge/AnnatarHe/count)](https://shelltime.xyz/users/AnnatarHe)

ShellTime is a lightweight CLI and background daemon that tracks your shell history, syncs AI coding agent telemetry and quotas, manages encrypted secrets, and syncs dotfiles to [shelltime.xyz](https://shelltime.xyz).

- **Fast shell tracking**: Buffers commands via a local daemon (`<8ms`, non-blocking) with SSH session grouping, exclude patterns, and optional E2E encryption.
- **AI coding agent telemetry**: Tracks sessions, tokens, costs, quota windows, and pull requests for **Claude Code**, **OpenAI Codex**, **Grok Build** (formerly Cursor), and **Google Antigravity**.
- **Encrypted Vault**: Store API keys and files on ShellTime, inject them into commands (`vault run`) or Podman containers (`vault podman-sync`), and inspect full access logs.
- **AI command assistant & dotfiles**: Ask for shell commands with local repo context (`shelltime q`) and sync dotfiles across machines.

## Install

### Homebrew (macOS)

```bash
brew install shelltime/tap/shelltime
```

### curl installer (macOS & Linux)

```bash
curl -sSL https://shelltime.xyz/i | bash
```

On macOS this uses Homebrew if available; otherwise it installs `shelltime` and `shelltime-daemon` into `~/.shelltime/bin`.

### Upgrade

```bash
shelltime update                     # curl installs (--check only compares versions)
brew upgrade shelltime/tap/shelltime # Homebrew installs
```

## Quick Start

Run a single command to sign in, install shell hooks (zsh, bash, fish), start the background daemon, and configure detected AI coding tools:

```bash
shelltime init
```

```
✓ Signed in as ada
✓ Daemon running
✓ zsh, Claude Code and Codex connected
    Restart Claude Code and Codex if they're open.
    Coding agents send prompts, responses and tool details to your account. To send less:
    https://github.com/shelltime/cli/blob/main/docs/AI_AGENTS.md#privacy

One step left:
  Open a new terminal window and run any command.

See it arrive: https://shelltime.xyz/start
```

- Run it again at any time: it keeps your sign-in and says what works, what isn't connected yet and when your account's last command arrived. `shelltime auth` signs in to another account.
- It names the agents to restart: sessions that were already open when it connected them don't report yet.
- Pass `--qrcode` to sign in by scanning a QR code with the ShellTime app on your phone, `--email you@example.com` to approve via the ShellTime iOS app (neither needs a browser), `--token <token>` for headless setups, or `--verbose` for detailed output.
- Grok Build Agents Window and Antigravity hooks live in each repository by default (or add `--global` to track all local workspaces). Grok Build Terminal UI (`grok`) sends native OpenTelemetry via `~/.grok/config.toml`.

<details>
<summary>Prefer step-by-step setup?</summary>

```bash
shelltime auth
shelltime hooks install
shelltime daemon install
shelltime cc install
shelltime codex install
shelltime grok install     # installs OTEL (~/.grok/config.toml) + repo hooks (or --global / --otel-only)
shelltime agy install      # run in a repo (or pass --global)
```

</details>

No browser on this machine? `shelltime init --qrcode` (or `shelltime auth --qrcode` for the sign-in alone) draws a QR code in the terminal (at least 40 columns by 24 rows). Scan it with the ShellTime app on an iPhone or Android phone that is signed in (**You**, then the scan button at the top), check that both show the same number, and approve.

## Commands

### Setup & Diagnostics

| Command | Description |
|---------|-------------|
| `shelltime init` | Set up this computer (sign-in, shell hooks, daemon, AI integrations), or say what works and what to do next |
| `shelltime auth` | Authenticate via browser, by scanning a QR code with the ShellTime app on your phone (`--qrcode`), iOS app (`--email`), or token (`--token`) |
| `shelltime doctor` | Diagnose setup issues (`--fix`, `--yes`, `--offline`, `--format json`) |
| `shelltime update` | Update `shelltime` and `shelltime-daemon` in place (`--check`, `--force`) |
| `shelltime web` | Open the ShellTime dashboard in your browser |
| `shelltime ios dl` | Open the ShellTime iOS App Store page |

### Shell Tracking & Search

| Command | Description |
|---------|-------------|
| `shelltime track` | Record a shell command event (invoked automatically by shell hooks) |
| `shelltime sync` | Manually flush pending local commands (`--dry-run`) |
| `shelltime ls` | List locally buffered commands (`--format json`) |
| `shelltime rg <text>` | Search synced command history (alias `grep`; filter by `--shell`, `--hostname`, `--result`, `--since`/`--until`, `--limit`) |
| `shelltime gc` | Compact synced local records and trim large logs (`--withLog` clears all logs) |

### AI Helper & Coding Agents

| Command | Description |
|---------|-------------|
| `shelltime q "<prompt>"` | Ask AI for a shell command using local context (alias for `query`; `--show-context` previews context) |
| `shelltime cc install\|uninstall` | Configure Claude Code OTEL telemetry in `~/.claude/settings.json` |
| `shelltime cc statusline` | Render the live Claude Code statusline (cost, quota, git branch, context) |
| `shelltime cc backfill` | Upload past Claude Code sessions from local transcripts (`--dry-run`, `--since`, `--until`) |
| `shelltime cc pr --session-id <id> <url>...` | Link pull requests to a Claude Code session |
| `shelltime cc projects` | Group existing local agent projects by git repository (`--dry-run`; also `codex projects`, `grok projects`) |
| `shelltime codex install\|uninstall\|backfill` | Manage OpenAI Codex OTEL config (`~/.codex/config.toml`) and session backfill |
| `shelltime grok install\|uninstall\|backfill` | Manage Grok Build OTEL (`~/.grok/config.toml`), hooks (`.cursor/hooks.json` or `--global`), and backfill (aliases `grok-build`, `cursor`) |
| `shelltime agy install\|uninstall\|backfill` | Manage Google Antigravity hooks (`.agents/hooks.json` or `--global`) and backfill (alias `antigravity`) |

### Vault

| Command | Description |
|---------|-------------|
| `shelltime vault ls [search]` | List secrets (alias `list`; `--tags`, `--format json`) |
| `shelltime vault set --name=NAME` | Create or update a secret value or `--file=PATH` (`--tags`, `--description`) |
| `shelltime vault get NAME` | Display a secret (`--full` to unmask, `-o PATH` to save with mode `0600`) |
| `shelltime vault run [picks] -- CMD` | Run a command with selected secrets injected as env vars (`--file-paths` for files) |
| `shelltime vault export [picks]` | Export secrets as `dotenv`, `shell`, or `json` (`--format`, `-o PATH`) |
| `shelltime vault podman-sync [picks]` | Sync secrets into Podman's `shell` secret driver and print `--secret` flags |
| `shelltime vault rm NAME` | Soft-delete a secret (alias `delete`; recoverable for 90 days) |
| `shelltime vault history\|restore\|deleted` | Inspect version history, restore older/deleted versions, or list deleted items |
| `shelltime vault logs [NAME]` | View vault access audit logs (`--details`, `--actions`, `--limit`, `--format json`) |

### Environment & Dotfiles

| Command | Description |
|---------|-------------|
| `shelltime hooks install\|uninstall` | Install or remove shell hooks (zsh, bash, fish) |
| `shelltime daemon install\|status\|reinstall\|uninstall` | Manage the `shelltime-daemon` background service (alias `restart` for `reinstall`) |
| `shelltime config view` | Show merged configuration (`--format json`) |
| `shelltime config enable\|disable <setting>` | Toggle boolean config switches (e.g. `ai.agent view,edit`, `agentHooks.sendContent`) |
| `shelltime alias import` | Import shell aliases from zsh/fish (`--full` re-imports all) |
| `shelltime dotfiles push\|pull` | Sync dotfiles (`--apps`/`-a` to filter, `--dry-run` on pull) |
| `shelltime schema` | Print JSON schema for config editor autocompletion (`-o <file>`) |

> Supported dotfiles apps: `nvim`, `fish`, `git`, `zsh`, `bash`, `ghostty`, `claude`, `starship`, `npm`, `ssh`, `kitty`, and `kubernetes`.

## AI Coding Agents

ShellTime supports live tracking, 10-minute quota sync (while each tool is running), PR linking, git-repo project grouping, and historical backfills across four agents:

| Agent | Setup | Tracking | Quota Sync |
|-------|-------|----------|------------|
| **Claude Code** | `shelltime cc install` | OTEL gRPC (`~/.claude/settings.json`) | Anthropic OAuth |
| **OpenAI Codex** | `shelltime codex install` | OTEL gRPC (`~/.codex/config.toml`) | `~/.codex/auth.json` |
| **Grok Build** | `shelltime grok install` | OTEL HTTP (`~/.grok/config.toml`) + hooks (`.cursor/hooks.json` or `--global`) | `~/.grok/auth.json` |
| **Google Antigravity** | `shelltime agy install` | Native hooks (`.agents/hooks.json` or `--global`) | `agy usage --json` |

### Claude Code Statusline

Add to `~/.claude/settings.json`:

```json
{
  "statusLine": {
    "type": "command",
    "command": "shelltime cc statusline"
  }
}
```

```text
🌿 main* | 🤖 Opus | 💰 $0.12 | 📊 $3.45 | 🚦 5h:23% 7d:12% | ⏱️ 5m30s | 📈 45%
```

See [docs/CC_STATUSLINE.md](docs/CC_STATUSLINE.md) for formatting and platform notes.

### Cloud Agents

In cloud agent VMs (Claude Code cloud, Grok Build Cloud Agents, Antigravity sandboxes/remote agents), ShellTime can run in AI-cloud-only mode (`SHELLTIME_CLOUD=true` or `aiCloudOnly: true`) so ephemeral VMs report agent sessions without registering as regular hosts.

- **Claude Code cloud**: Detected automatically via `CLAUDE_CODE_REMOTE=true`.
- **Grok Build Cloud Agents & Antigravity sandboxes**: Commit repo hooks (`shelltime grok install` / `shelltime agy install`), set `SHELLTIME_CLOUD=true`, and run `shelltime-daemon`.
- **Antigravity remote agents**: Add `curl -fsSL https://raw.githubusercontent.com/shelltime/installation/main/cloud.bash | bash` to the VM setup script with `SHELLTIME_TOKEN` set.

For privacy controls, global vs. repo hooks, backfilling, git-repo grouping, PR linking, and cloud VM details, see [docs/AI_AGENTS.md](docs/AI_AGENTS.md).

## Secrets Vault

Store encrypted secrets (up to 32 KiB) and files (up to 256 KiB) with 90-day version history and full caller audit logs:

```bash
shelltime vault set --name=OPENAI_API_KEY --tags=prod      # hidden prompt (or pipe via stdin)
export OPENAI_API_KEY=$(shelltime vault get OPENAI_API_KEY --full)
shelltime vault run --tags prod -- npm start               # inject env vars without touching disk
podman run $(shelltime vault podman-sync --tags prod) img  # dynamic Podman secrets
```

See [docs/VAULT.md](docs/VAULT.md) for files, Podman secrets, access logs, and direct HTTP API usage.

## Daemon Mode & Configuration

Running the background daemon keeps shell prompts fast and is required for AI OTEL collection, quota sync, and E2E encryption:

| Mode | Prompt Latency | Blocks Shell? |
|------|---------------|---------------|
| Direct | ~100ms+ | Yes |
| Daemon | `<8ms` | No |

`shelltime daemon install` registers `shelltime-daemon` via `launchd` (macOS) or `systemd --user` (Linux). It listens on `/tmp/shelltime.sock` (`socketPath`), receives OTEL gRPC on `localhost:54027` (`aiCodeOtel.grpcPort`), and receives OTEL HTTP on `localhost:54028` (`aiCodeOtel.httpPort`).

Configuration lives under `~/.shelltime/`:
- Base config: `config.yaml` (also supports `.yml`, `.toml`)
- Local overrides: `config.local.yaml` (merged over base)
- JSON schema: `config-schema.json` (generated by `shelltime auth`)

```yaml
token: "your-api-token"
flushCount: 10
gcTime: 14
dataMasking: true

exclude:
  - ".*password.*"
  - "^export .*"
```

See [docs/CONFIG.md](docs/CONFIG.md) for every setting, proxy options, storage engines, and defaults.

## Security & Privacy

- **Exclude patterns** (`exclude`) drop matching commands completely. Use them for commands that must never be uploaded.
- **Data masking** (`dataMasking`, on by default) masks the API keys, tokens and passwords it recognizes in commands, and in what the Grok Build and Antigravity hooks send, before upload. It is best effort: see [what it covers](docs/CONFIG.md#data-masking).
- **Vault `--value` redaction** replaces inline `--value` arguments with `'***'` across shell tracking, agent hooks, OTEL, and backfills.
- **E2E encryption** (`encrypted: true`, daemon mode) encrypts command uploads with RSA + AES-GCM and fails closed if key fetch or encryption fails.
- **Strict permissions & opt-outs**: `shelltime auth` writes `~/.shelltime` (`0700`) and `config.yaml` (`0600`); prompt/response telemetry can be disabled per agent or via `shelltime config disable agentHooks.sendContent`.

## Development

Requires **Go 1.27.5** (see `go.mod`):

```bash
go build -o shelltime ./cmd/cli/main.go
go build -o shelltime-daemon ./cmd/daemon/main.go
go test -timeout 3m -coverprofile=coverage.txt -covermode=atomic ./...
go fmt ./... && go vet ./...
mockery                                                   # regenerate mocks after interface changes
go -C perf test -run '^$' -bench . -benchtime 50x -count 5 # benchmark `shelltime track` latency
```

> **Module path note:** The product is **ShellTime** (`shelltime.xyz`), while the Go module path is `github.com/malamtime/cli`. This is intentional — keep `ShellTime` in docs and `github.com/malamtime/cli` in Go imports.

Contributor and agent guides live in [AGENTS.md](AGENTS.md), [CLAUDE.md](CLAUDE.md), and [perf/README.md](perf/README.md).

## Documentation

- [Configuration Guide](docs/CONFIG.md)
- [AI Coding Agents Guide](docs/AI_AGENTS.md)
- [Claude Code Statusline Guide](docs/CC_STATUSLINE.md)
- [Secrets Vault Guide](docs/VAULT.md)
- [Dashboard](https://shelltime.xyz) · [Issues](https://github.com/shelltime/cli/issues)

## License

[MIT](LICENSE) © 2026 ShellTime Team.
