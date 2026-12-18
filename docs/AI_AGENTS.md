# AI Coding Agent Integrations

ShellTime tracks usage, sessions, tokens, costs, quota windows, and pull requests across **Claude Code**, **OpenAI Codex**, **Cursor**, and **Google Antigravity**.

> **Prerequisite:** Most live tracking and quota sync features require the background daemon (`shelltime daemon install`).

## Overview

| Agent | Setup Command | Collection Method | Quota Sync (10 min) | Backfill |
|-------|---------------|-------------------|---------------------|----------|
| **Claude Code** | `shelltime cc install` | OTEL gRPC (`~/.claude/settings.json`) | Anthropic OAuth | `shelltime cc backfill` |
| **OpenAI Codex** | `shelltime codex install` | OTEL gRPC (`~/.codex/config.toml`) | `~/.codex/auth.json` | `shelltime codex backfill` |
| **Cursor** | `shelltime cursor install` | Native hooks (`.cursor/hooks.json`) | Cursor API / `state.vscdb` | `shelltime cursor backfill` |
| **Google Antigravity** | `shelltime agy install` | Native hooks (`.agents/hooks.json`) | `agy usage --json` | `shelltime agy backfill` |

---

## Claude Code & OpenAI Codex (OTEL)

`shelltime cc install` and `shelltime codex install` configure each tool's OpenTelemetry exporter to send metrics, logs, and traces to the local daemon on `localhost:54027` (`aiCodeOtel.grpcPort`).

- **Claude Code**: Writes OTEL environment variables into the `env` block of `~/.claude/settings.json` (reaching terminal, desktop, and IDE sessions) and removes legacy shell rc blocks. Restart running sessions afterward.
- **Codex**: Merges ShellTime's managed keys into the `[otel]` table of `~/.codex/config.toml` while preserving your other `[otel]` settings.

### Telemetry privacy controls

By default, OTEL captures prompts, tool details (commands, file paths, truncated inputs/outputs, errors), and assistant responses alongside token/cost counts. To exclude content:

- **Claude Code** (`~/.claude/settings.json` `env`): set `OTEL_LOG_USER_PROMPTS`, `OTEL_LOG_TOOL_DETAILS`, or `OTEL_LOG_ASSISTANT_RESPONSES` to `0`.
- **Codex** (`~/.codex/config.toml` `[otel]`): set `log_user_prompt`, `log_agent_responses`, or `log_guardian_assessments` to `false`.

Re-running `install` resets these keys. Run `shelltime doctor` (or `shelltime doctor --fix`) to detect and update configs written by older CLI versions.

### Codex quota tracking

While a Codex process is running, `shelltime-daemon` reads the local ChatGPT-authenticated Codex token from `~/.codex/auth.json` and syncs your plan, active rate-limit windows (whatever windows Codex returns for your account), reset times, and credit status every 10 minutes. The Codex access token never leaves your machine.

### Claude Code statusline

See [docs/CC_STATUSLINE.md](CC_STATUSLINE.md) for statusline setup, output symbols, and troubleshooting.

---

## Cursor & Google Antigravity (Hooks)

Cursor and Google Antigravity do not export OpenTelemetry, so ShellTime integrates via their native lifecycle hooks. Each hook invokes `shelltime hook-ingest`, passes the event to the daemon (or queues it in `~/.shelltime/agent-hooks.pending.jsonl` when the daemon is stopped), and immediately returns a pass-through response so the agent is never blocked or altered.

### Repository hooks (default — works with Cloud Agents)

Run inside a git repository and commit the generated hook file:

```bash
shelltime cursor install   # updates .cursor/hooks.json
shelltime agy install      # updates .agents/hooks.json (group: "shelltime")
```

- **Cursor** registers `beforeSubmitPrompt`, `postToolUse`, `postToolUseFailure`, `afterAgentResponse`, `stop`, `sessionStart`, and `sessionEnd`.
- **Antigravity** registers a `shelltime` group with `SessionStart`, `PreInvocation`, `PostToolUse`, `PostInvocation`, and `Stop`. Because Antigravity requires strict JSON, files with comments, trailing commas, or a BOM are left untouched with an error.
- **Collaborator-safe**: Each hook runs a self-contained POSIX shell snippet that checks for `shelltime` and `shelltime-daemon` (including `~/.shelltime/bin`, `/opt/homebrew/bin`, and `/usr/local/bin`). On machines without ShellTime, the hook quietly passes through with exit code 0.
- **Platform**: Hooks require macOS or Linux (Windows is refused because `shelltime-daemon` does not run on Windows).

### Global hooks (every workspace on this machine)

To track all local folders without committing hook files:

```bash
shelltime cursor install --global   # writes ~/.cursor/hooks.json
shelltime agy install --global      # writes ~/.gemini/config/hooks.json (group: "shelltime-global")
```

- Cloud runs do not read global hook files, so repositories using Cloud Agents still need repo-level hooks.
- You can safely keep both installed: repository hooks automatically yield to global hooks locally so events are never double-counted.
- `uninstall` removes ShellTime from both the current repo and global config; `uninstall --global` removes only the global hooks. Restart the agent after changing hooks.

### Hook privacy & token capture

- Hooks capture prompts, responses, tool names/inputs, workspace path, and per-turn token counts. Raw tool output is never stored or uploaded.
- Data masking and your `exclude` patterns apply automatically.
- To send only activity and token counts without prompt/response/tool text:
  ```bash
  shelltime config disable agentHooks.sendContent
  ```
- **Token counts**: Cursor includes token counts on its `stop` hook; Antigravity reads completed model steps from the local `.jsonl` transcript referenced by `transcriptPath`.

---

## Cloud Agents

In cloud/sandbox agent environments, set `SHELLTIME_CLOUD=true` (or `aiCloudOnly: true` in `~/.shelltime/config.yaml`) so ShellTime collects only AI agent telemetry and does not register the ephemeral VM as a regular host.

- **Claude Code cloud**: Detected automatically via `CLAUDE_CODE_REMOTE=true`.
- **Cursor Cloud Agents**: Install ShellTime, authenticate (`shelltime auth --token ...`), set `SHELLTIME_CLOUD=true`, and start `shelltime-daemon` with that environment variable. Repo-level `.cursor/hooks.json` handles the rest.
- **Antigravity Gemini API sandbox**: Same setup as Cursor Cloud Agents, with repo-level `.agents/hooks.json`. The sandbox's OS user (`antigravity`) automatically tags Antigravity events as cloud sessions, and `SHELLTIME_CLOUD=true` enables AI-cloud-only mode.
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
shelltime cursor backfill            # Cursor billed usage events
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
  - **Cursor**: Cursor's `GetFilteredUsageEvents` API using `CURSOR_AUTH_TOKEN`, `CURSOR_API_KEY`, `cursor.apiKey` in config, `~/.cursor/auth.json`, or Cursor IDE's `state.vscdb`. The daemon also syncs Cursor quota and recent usage every 10 minutes while Cursor is running.
  - **Antigravity**: Local SQLite conversation DBs under `~/.gemini/antigravity*`, `~/.config/antigravity`, or `ANTIGRAVITY_DATA_DIR`. The daemon also scans modified DBs and runs `agy usage --json` for quota every 10 minutes while Antigravity is running.

---

## Project Grouping (Git Repositories)

ShellTime groups coding agent sessions by git repository (`https://<host>/<path>`, stripped of credentials) instead of local directory path, so worktrees, subfolders, and moved clones stay under one project. Sessions outside a git repo (or without a remote) are grouped by machine and folder.

- On startup, the daemon runs a one-time migration for older folder-based projects on this machine (writing `~/.shelltime/project-repositories.v1` when complete).
- To run or preview this migration manually (for example, after mounting an external drive):
  ```bash
  shelltime cc projects --dry-run
  shelltime cc projects            # alias: shelltime codex projects
  ```
- To opt out of sending repository URLs, set `aiCodeOtel.sendRepository: false` in `~/.shelltime/config.yaml` and run `shelltime daemon reinstall`.

---

## Linking Pull Requests to AI Sessions

ShellTime links opened pull requests back to the AI session that created them:

- **Claude Code**: The [ShellTime Claude Code mod](https://github.com/shelltime/claude-code-mods) detects `gh pr create` and runs `shelltime cc pr --session-id <id> <url>...` (sends via daemon or directly; idempotent).
- **Cursor & Antigravity**: `shelltime hook-ingest` extracts created PR URLs from successful `gh pr create` and GitHub MCP `create_pull_request` calls without storing raw tool output.
- **Server-side fallback**: For Codex or sessions without local PR capture, ShellTime detects PR creation in forwarded telemetry and confirms it via the ShellTime GitHub App (requires connecting the GitHub App in your ShellTime settings).
