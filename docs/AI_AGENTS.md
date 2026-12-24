# AI Coding Agent Integrations

ShellTime tracks usage, sessions, tokens, costs, quota windows, and pull requests across **Claude Code**, **OpenAI Codex**, **Grok Build** (formerly Cursor), and **Google Antigravity**.

> **Prerequisite:** Most live tracking and quota sync features require the background daemon (`shelltime daemon install`).

## Overview

| Agent | Setup Command | Collection Method | Quota Sync (10 min) | Backfill |
|-------|---------------|-------------------|---------------------|----------|
| **Claude Code** | `shelltime cc install` | OTEL gRPC (`~/.claude/settings.json`) | Anthropic OAuth | `shelltime cc backfill` |
| **OpenAI Codex** | `shelltime codex install` | OTEL gRPC (`~/.codex/config.toml`) | `~/.codex/auth.json` | `shelltime codex backfill` |
| **Grok Build** | `shelltime grok install` | OTEL HTTP (`~/.grok/config.toml`) + hooks (`.cursor/hooks.json`) | `~/.grok/auth.json` | `shelltime grok backfill` |
| **Google Antigravity** | `shelltime agy install` | Native hooks (`.agents/hooks.json`) | `agy usage --json` | `shelltime agy backfill` |

---

## Claude Code, OpenAI Codex & Grok Build TUI (OTEL)

`shelltime cc install` and `shelltime codex install` configure OpenTelemetry gRPC export to `localhost:54027` (`aiCodeOtel.grpcPort`). `shelltime grok install` (or `--otel-only`) configures Grok Build Terminal UI (`grok`) to export OpenTelemetry over `http/protobuf` to `http://localhost:54028` (`aiCodeOtel.httpPort`).

- **Claude Code**: Writes OTEL environment variables into the `env` block of `~/.claude/settings.json` (reaching terminal, desktop, and IDE sessions) and removes legacy shell rc blocks. Restart running sessions afterward.
- **Codex**: Merges ShellTime's managed keys into the `[otel]` table of `~/.codex/config.toml` while preserving your other `[otel]` settings.
- **Grok Build TUI**: Merges ShellTime's managed `otel_*` keys into `[telemetry]` in `$GROK_HOME/config.toml` (default `~/.grok/config.toml`) using `otel_protocol = "http/protobuf"`, preserving all other settings and your comments.

By default the telemetry carries prompts, tool details and responses next to the token and cost counts: see [Privacy](#privacy). Re-running `install` resets ShellTime's keys. Run `shelltime doctor` (or `shelltime doctor --fix`) to detect and update configs written by older CLI versions.

### Codex quota tracking

While a Codex process is running, `shelltime-daemon` reads the local ChatGPT-authenticated Codex token from `~/.codex/auth.json` and syncs your plan, active rate-limit windows (whatever windows Codex returns for your account), reset times, and credit status every 10 minutes. The Codex access token never leaves your machine.

### Claude Code statusline

See [docs/CC_STATUSLINE.md](CC_STATUSLINE.md) for statusline setup, output symbols, and troubleshooting.

---

## Grok Build Agents Window & Google Antigravity (Hooks)

Grok Build Agents Window (Desktop App & Cloud Agents, formerly Cursor) and Google Antigravity integrate via native lifecycle hooks. Each hook invokes `shelltime hook-ingest`, passes the event to the daemon (or queues it in `~/.shelltime/agent-hooks.pending.jsonl` when the daemon is stopped), and immediately returns a pass-through response so the agent is never blocked or altered.

> **Automatic deduplication:** When Grok Build TUI runs with `[compat.cursor] hooks = true` (default) and its native OTEL already reaches the daemon (`~/.grok/config.toml` points at the HTTP receiver and `aiCodeOtel` is enabled on its default port), `shelltime hook-ingest` detects `GROK_HOOK_EVENT` and skips recording the compat hook so sessions are never double-counted.

### Repository hooks (default — works with Cloud Agents)

Run inside a git repository and commit the generated hook file:

```bash
shelltime grok install     # updates .cursor/hooks.json + ~/.grok/config.toml (aliases: grok-build, cursor)
shelltime agy install      # updates .agents/hooks.json (group: "shelltime")
```

- **Grok Build** registers `beforeSubmitPrompt`, `postToolUse`, `postToolUseFailure`, `afterAgentResponse`, `stop`, `sessionStart`, and `sessionEnd` in `.cursor/hooks.json` (use `--hooks-only` or `--otel-only` to configure just one).
- **Antigravity** registers a `shelltime` group with `SessionStart`, `PreInvocation`, `PostToolUse`, `PostInvocation`, and `Stop`. Because Antigravity requires strict JSON, files with comments, trailing commas, or a BOM are left untouched with an error.
- **Collaborator-safe**: Each hook runs a self-contained POSIX shell snippet that checks for `shelltime` and `shelltime-daemon` (including `~/.shelltime/bin`, `/opt/homebrew/bin`, and `/usr/local/bin`). On machines without ShellTime, the hook quietly passes through with exit code 0.
- **Platform**: Hooks require macOS or Linux (Windows is refused because `shelltime-daemon` does not run on Windows).

### Global hooks (every workspace on this machine)

To track all local folders without committing hook files:

```bash
shelltime grok install --global     # writes ~/.cursor/hooks.json (+ ~/.grok/config.toml)
shelltime agy install --global      # writes ~/.gemini/config/hooks.json (group: "shelltime-global")
```

- Cloud runs do not read global hook files, so repositories using Cloud Agents still need repo-level hooks.
- You can safely keep both installed: repository hooks automatically yield to global hooks locally so events are never double-counted.
- `uninstall` removes ShellTime from both the current repo, global config, and `~/.grok/config.toml`; `uninstall --global` removes only global hooks. Restart the agent after changing hooks.

### What hooks record

- Prompts, responses, tool names and inputs, the workspace folder, and per-turn token counts. Raw tool output is never stored or uploaded. To send less, see [Privacy](#privacy).
- **Token counts**: Grok Build includes token counts on its `stop` hook; Antigravity reads completed model steps from the local `.jsonl` transcript referenced by `transcriptPath`.

---

## Privacy

<!-- Released CLIs link to #privacy after every install: keep this heading. -->

`install` turns on content as well as counts, and all of it goes to your ShellTime account. To send less:

| Agent | Sent besides tokens, cost and activity | To keep it out |
|-------|----------------------------------------|----------------|
| **Claude Code** | Prompts, tool details (Bash commands, file paths, truncated tool input, tool errors), assistant responses | In the `env` of `~/.claude/settings.json`, set `OTEL_LOG_USER_PROMPTS`, `OTEL_LOG_TOOL_DETAILS` or `OTEL_LOG_ASSISTANT_RESPONSES` to `0` |
| **Codex** | Prompts, tool details (shell commands, patches and other arguments, truncated output, tool errors), final responses, the rationale of automated approval reviews | In `[otel]` of `~/.codex/config.toml`, set `log_user_prompt`, `log_agent_responses` or `log_guardian_assessments` to `false` |
| **Grok Build** Terminal UI | Prompts, assistant responses, tool names and details (tool content stays off) | In `[telemetry]` of `~/.grok/config.toml`, set `otel_log_user_prompts`, `otel_log_assistant_responses` or `otel_log_tool_details` to `false` |
| **Grok Build** and **Antigravity** hooks | Prompts, responses, tool names and inputs (shell commands, file paths), the workspace folder | `shelltime config disable agentHooks.sendContent` |

- Re-running `cc`, `codex` or `grok install` resets that agent's telemetry settings; `agentHooks.sendContent` stays as you set it.
- Data masking and your `exclude` patterns apply to hook events, not to telemetry.

---

## Cloud Agents

In cloud/sandbox agent environments, set `SHELLTIME_CLOUD=true` (or `aiCloudOnly: true` in `~/.shelltime/config.yaml`) so ShellTime collects only AI agent telemetry and does not register the ephemeral VM as a regular host.

Give a cloud environment a token of its own that can only send agent data: create it under **Settings › API Tokens** on the web starting from **Cloud agent or CI** (`agents:write`). Add `vault:read` only when the agent has to read secrets. See [Token permissions](CONFIG.md#token-permissions).

- **Claude Code cloud**: Detected automatically via `CLAUDE_CODE_REMOTE=true`.
- **Grok Build Cloud Agents**: Install ShellTime, authenticate (`shelltime auth --token ...`), set `SHELLTIME_CLOUD=true`, and start `shelltime-daemon` with that environment variable. Repo-level `.cursor/hooks.json` handles the rest.
- **Antigravity Gemini API sandbox**: Same setup as Grok Build Cloud Agents, with repo-level `.agents/hooks.json`. The sandbox's OS user (`antigravity`) automatically tags Antigravity events as cloud sessions, and `SHELLTIME_CLOUD=true` enables AI-cloud-only mode.
- **Antigravity remote agents (`antigravity.google.com/remote`)**: Remote VMs do not execute `.agents/hooks.json` or `~/.gemini/config/hooks.json`; instead they run commands via `bash -l -c <command>` with `JULES_SESSION_ID`. Add this to your environment setup script with `SHELLTIME_TOKEN` set:
  ```bash
  curl -fsSL https://raw.githubusercontent.com/shelltime/installation/main/cloud.bash | bash
  ```
  This installs ShellTime and a login profile hook that reports each command (`shelltime hook-ingest --agent agy --event ShellCommand`) under one session per VM. Prompts, replies, and token counts are not available inside remote VMs.

See [`aiCloudOnly` in CONFIG.md](CONFIG.md#ai-cloud-only) for full behavior.

---

## Backfilling Historical Usage

Upload past local sessions and usage data:

```bash
shelltime cc backfill --dry-run      # preview without uploading
shelltime cc backfill                # Claude Code transcripts
shelltime codex backfill             # Codex session files
shelltime grok backfill              # Grok Build local TUI sessions + account usage history
shelltime agy backfill               # Antigravity local conversation DBs
```

Common flags:
- `--since YYYY-MM-DD` / `--until YYYY-MM-DD` — limit date range
- `--no-prompts` — upload prompt lengths without prompt text
- `--ai-summary` — generate AI session summaries (uses monthly AI credits)
- `--dry-run` — preview what would be uploaded

Details:
- Already-synced sessions and currently running sessions are skipped automatically, so re-running is safe.
- **Data sources**:
  - **Claude Code**: `~/.claude/projects`, `~/.config/claude/projects`, or `CLAUDE_CONFIG_DIR` (note: Claude Code cleans up transcripts after 30 days by default).
  - **Codex**: `~/.codex/sessions`, `~/.codex/archived_sessions`, or `CODEX_HOME`.
  - **Grok Build**: Local TUI sessions under `$GROK_HOME/sessions/` (default `~/.grok/sessions/`; Grok Build 2.x: `~/.grok/agent-host/sessions/`) plus Grok Build / Cursor's `GetFilteredUsageEvents` API using `GROK_BUILD_AUTH_TOKEN` / `CURSOR_AUTH_TOKEN`, `GROK_BUILD_API_KEY` / `CURSOR_API_KEY`, `grokBuild.apiKey` (or `cursor.apiKey`) in config, the TUI login in `$GROK_HOME/auth.json` (default `~/.grok/auth.json`), `~/.cursor/auth.json`, or `state.vscdb`. The daemon also syncs Grok Build quota (weekly or monthly pools) and recent usage every 10 minutes while Grok Build (`Grok Build`, `Cursor`, or `grok`) is running.
  - **Antigravity**: Local SQLite conversation DBs under `~/.gemini/antigravity*`, `~/.config/antigravity`, or `ANTIGRAVITY_DATA_DIR`. The daemon also scans modified DBs and runs `agy usage --json` for quota every 10 minutes while Antigravity is running.

---

## Project Grouping (Git Repositories)

ShellTime groups coding agent sessions by git repository (`https://<host>/<path>`, stripped of credentials) instead of local directory path, so worktrees, subfolders, and moved clones stay under one project. Sessions outside a git repo (or without a remote) are grouped by machine and folder.

- On startup, the daemon runs a one-time migration for older folder-based projects on this machine (writing `~/.shelltime/project-repositories.v1` when complete).
- To run or preview this migration manually (for example, after mounting an external drive):
  ```bash
  shelltime cc projects --dry-run
  shelltime cc projects            # aliases: shelltime codex projects, shelltime grok projects
  ```
- To opt out of sending repository URLs, set `aiCodeOtel.sendRepository: false` in `~/.shelltime/config.yaml` and run `shelltime daemon reinstall`.

---

## Linking Pull Requests to AI Sessions

ShellTime links opened pull requests back to the AI session that created them:

- **Claude Code**: The [ShellTime Claude Code mod](https://github.com/shelltime/claude-code-mods) detects `gh pr create` and runs `shelltime cc pr --session-id <id> <url>...` (sends via daemon or directly; idempotent).
- **Grok Build Agents Window & Antigravity**: `shelltime hook-ingest` extracts created PR URLs from successful `gh pr create` and GitHub MCP `create_pull_request` calls without storing raw tool output.
- **Server-side fallback**: For Codex, Grok Build TUI, or sessions without local PR capture, ShellTime detects PR creation in forwarded telemetry and confirms it via the ShellTime GitHub App (requires connecting the GitHub App in your ShellTime settings).
