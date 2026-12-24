# CLAUDE.md

Guidance for Claude Code when working in this repository.

## Project Overview

ShellTime CLI is a Go (**1.27.5+**) monorepo with two binaries:
- `shelltime` (`cmd/cli/main.go`): CLI for command tracking, search, AI agent integrations, secrets vault, and dotfiles.
- `shelltime-daemon` (`cmd/daemon/main.go`): Background service for async command sync, editor heartbeats, OTEL gRPC and HTTP ingestion, agent hooks, and periodic quota sync.

**Naming rule:** Use `ShellTime` / `shelltime.xyz` in public-facing docs and CLI output, and `github.com/malamtime/cli` for Go imports. This mismatch is intentional — never "fix" either.

**Grok Build is Cursor renamed.** Users see `Grok Build` and `shelltime grok` (aliases `grok-build`, `cursor`). Stored and wire names stay `cursor` so old and new sessions unify: `AICodeOtelSourceGrokBuild = "cursor"`, `hook-ingest --agent cursor`, `.cursor/hooks.json`, `/api/v1/cursor-usage`, and the Go identifiers. Never rename those.

## Development Commands

```bash
# Build
go build -o shelltime ./cmd/cli/main.go
go build -o shelltime-daemon ./cmd/daemon/main.go
go build -ldflags "-X main.version=v0.1.0 -X main.commit=$(git rev-parse HEAD) -X main.date=$(date -u +%Y-%m-%d) -X main.uptraceDsn=<dsn>" -o shelltime ./cmd/cli/main.go

# Test
go test -timeout 3m -coverprofile=coverage.txt -covermode=atomic ./...
go test ./commands/... ./daemon/... ./model/... ./agenthook/...
go test -run TestHandlerName ./daemon/

# Mocks & lint (CI runs mockery before tests; outputs gitignored model/mock_*.go)
mockery
go fmt ./... && go vet ./...

# Latency benchmarks (perf/ is a separate Go module; skipped by root ./...)
go -C perf test -run '^$' -bench . -benchtime 50x -count 5
perf/compare.sh origin/main
```

- `Track/*` benchmarks skip when a live daemon owns `/tmp/shelltime.sock`. `.github/workflows/perf.yaml` warns (never fails) on >10% and >0.25 ms regressions (`p < 0.05`). See `perf/README.md`.

## Repository Layout

| Path | Responsibility |
|------|----------------|
| `cmd/cli/`, `cmd/daemon/` | Entrypoints, flag/telemetry setup, DI wiring |
| `commands/` | CLI commands (`urfave/cli/v3`), one file per command; `base.go` holds injected services |
| `daemon/` | Unix socket server, Watermill pub/sub, OTEL gRPC and HTTP receivers, batchers, periodic timers |
| `model/` | Config, API clients, crypto, command stores, shell hooks, service installers, dotfiles, vault helpers |
| `agenthook/` | Grok Build & Antigravity hook normalization, PR URL extraction, pass-through responses (no dependency on `model`) |
| `stloader/` | Terminal spinner/loader helper |
| `perf/` | Standalone Go module for `shelltime track` latency benchmarks and release diff reporting |
| `fixtures/`, `docs/` | Reusable test fixtures and user-facing documentation (`CONFIG.md`, `AI_AGENTS.md`, `CC_STATUSLINE.md`, `VAULT.md`) |

Keep code within these package boundaries — do not mix CLI wiring, daemon internals, and model logic.

## Testing Rules & Isolation

- Use **testify** (`suite.Suite` for stateful daemon flows, e.g. `daemon/cc_info_handler_test.go`; table-driven tests for pure logic).
- **Never reach the host's live daemon, real `$HOME`, or host CLIs** (a live daemon uploads to a real account):
  - `commands/main_test.go` redirects `trackSocketPath` and `queryTipCountPath`; all other tests use a temp `socketPath`.
  - `commands` and `daemon` `TestMain` clear `CLAUDE_CODE_REMOTE*` and `SHELLTIME_CLOUD`.
  - `commands`, `daemon`, `model`, and `agenthook` `TestMain` stub `agenthook.OSUserLookup` (OS user `antigravity` triggers cloud detection).
  - `daemon` and `model` `TestMain` set a temporary `HOME` so queued retry files (`sync-pending.jsonl`, `coding-heartbeat.data.log`) never pollute `~/.shelltime`.
  - `daemon` `TestMain` stubs `fetchAntigravityQuotaFunc` (never runs host `agy`).
  - Tests that touch Grok Build files set both `HOME` and `GROK_HOME`: `GROK_HOME` wins over `~/.grok`, and no `TestMain` clears it.
  - Vault Podman tests swap `vaultPodman` and `vaultSelf` (never run host `podman`).

## Architecture & Key Invariants

### CLI & Dependency Injection
- **CLI framework**: `github.com/urfave/cli/v3`. Every command with an `Action` **must** set `StopOnNthArg: flagsEndAtFirstArg` (`commands/cli_parse.go`) so flag parsing stops at the first positional argument (matching v2; essential for `vault run` and pass-through args).
- **Services** (`model/`): `ConfigService`, `AIService` (SSE streaming via `POST /api/v1/ai/command-suggest`), and `CommandService` (binary lookup with fallback paths for the daemon's limited `PATH`). Injected in `cmd/cli/main.go` via `commands.InjectVar()` and `commands.InjectAIService()`.
- **Sign-in** (`commands/auth.go`): browser handshake, `--email` (push to the app) or `--qrcode` (`commands/auth_qr.go`, `commands/qr_terminal.go`). The last two share `model.AppApprovalService` and `waitForAppApproval`; a QR request also reports `scanned` with the number to compare. The code is half blocks with every color set (a code in a dark terminal's own colors is inverted), error correction Q because the mark covers the middle, and must stay within 40×24 for the production address.
- **Error reporting** (`commands/exit.go`): `main` logs errors where `ShouldLog(err)` is true, prints via `ReportError` unless already `reported(err)`, and exits with `ExitCode(err)` (`VaultRunExitError` forwards the child command's exit code).

### `shelltime init` (`commands/init.go`, `commands/init_summary.go`)
- It ends on what is true and one next step: `✓` for what the server or the daemon's socket confirmed (the account, the daemon, the shells and agents it connected), `○` with the command under it for what isn't connected or doesn't answer yet, `✗` for what failed. The last line is one link: `/start` until the account's first command, then its commands page (without a shell hook its coding agent page) or the dashboard. With nothing connected it is the way to connect, never "See it arrive". Never print "ready" for something nobody checked.
- Running it again keeps a saved sign-in unless the server refuses it, so also when the server doesn't answer (`savedSignIn`); only `--token`, `--email`, `--qrcode` or a refused token sign in anew. A `--token` the server refuses ends init before it replaces the saved one (`errTokenRejected`), except `model.ProxyInjectedToken`. One the server doesn't answer about is saved, but `○`, not `✓` (`unconfirmed`), and so are a saved sign-in it names no account for and a browser, `--email` or `--qrcode` sign-in's token once the server refuses it.
- An agent whose config this run changed (`changesFile`) is named to restart under the connected line: sessions already open don't have it. That run also says what agents send, with `privacyDocsURL`. An agent only the current repository's hooks record is `○ … connected in this repository only`, never "not connected".
- Without a shell hook (an AI cloud environment) the agents say whether this computer was set up before (`initSetup.ready`), and the account's last command, which came from another computer, isn't shown.
- `model.FetchSetupStatus` reads the login and the last command (GraphQL `User.setup`), and only the login from an older server. Without an answer, init says less; it never fails because of it.

### Config, Proxy, Auth & Cloud Mode
- **Config files**: `~/.shelltime/config.yaml` (preferred; `.yml`/`.toml` also supported) merged with `config.local.*`.
- **Boolean switches**: `shelltime config enable|disable` (`commands/config_set.go`, `model/config_edit.go`) patches only target lines (YAML node positions / TOML `unstable` parser) and verifies the decoded diff before saving.
- **Outbound proxy**: Configured once at startup via `model.ConfigureProxy` (`proxy.url` / `proxy.noProxy`). **Every outbound HTTP client must use `model.NewHTTPClient` or `model.HTTPTransport()`.**
- **Auth header**: Always set via `setCLIAuthorization` — never manually. When the token is `model.ProxyInjectedToken` (`proxy-injected`), requests omit `Authorization` so the cloud environment proxy can inject it.
- **Token permissions** (`model/token_scope.go`): a token carries scopes (`agents:write`, …). A 403 whose `reason` is `insufficient_scope` is `model.IsInsufficientScope(err)`, and its message names the missing permission: print it as it is. Every background sender drops what is refused this way as if it were sent; never queue or retry it, nor count it as the server failing. Any other 403 is kept and retried. `CLITokenScopes` mirrors the server's list, and a command that needs a new one goes in the table in `docs/CONFIG.md`.
- **AI cloud only** (`model.IsAICloudOnly`): Auto-enabled when `CLAUDE_CODE_REMOTE=true` or `SHELLTIME_CLOUD=true` (explicit config or `SHELLTIME_CLOUD=false` overrides; OS user `antigravity` only tags Antigravity events as cloud, not the machine). Drops shell tracking, heartbeats, bolt store, circuit breaker, dotfiles, aliases, and shell hooks; allows OTEL, agent hooks, `cc pr`, and session-project.

### Daemon Pipeline & Background Services
`cmd/daemon/main.go` wires: **Unix socket** (`/tmp/shelltime.sock`) → **Watermill `GoChannel`** → **`SocketTopicProcessor`**. Optional services follow `check enabled → create → start → defer stop` with graceful SIGINT/SIGTERM shutdown.

| Service / Component | File(s) | Key Behavior |
|---------------------|---------|--------------|
| **Track flush timer** | `daemon/track_flush.go`, `daemon/handlers.track.go` | Uploads first command immediately, then on `flushCount` or `flushInterval` (default 30s, min 5s). Single `time.AfterFunc` publishes internal-only `track_flush`; exponential backoff up to 30m on failure. |
| **Heartbeat resync** | `daemon/handlers.heartbeat.go`, `daemon/heartbeat_resync.go` | Socket returns `{"status":"disabled"}` if code tracking is off. Posts to `/api/v1/heartbeats`; failed/shutdown-drained batches append to `~/.shelltime/coding-heartbeat.data.log` and retry every 30m in chunks ≤500. |
| **Sync circuit breaker** | `daemon/circuit_breaker.go` | Persists failed syncs to `~/.shelltime/sync-pending.jsonl` (locked read-republish-rewrite) with hourly recovery. |
| **AICodeOtel server** | `daemon/aicode_otel*.go` | OTLP receivers on `:54027` (gRPC, `aiCodeOtel.grpcPort`: Claude Code, Codex) and `:54028` (HTTP, `aiCodeOtel.httpPort`: Grok Build), sharing one processor that forwards metrics, logs, and spans to `/api/v1/cc/otel`. Drops unused Codex `sse_event`s (`isUnusedCodexSSEEvent`), caps long attributes at `AICodeOtelMaxLongAttributeBytes` (16 KB), tags `ccr.session.id` in Claude Code cloud VMs. |
| **Agent hook batcher** | `daemon/agent_hooks.go`, `daemon/agent_hooks_resync.go` | Batches Grok Build/Antigravity events to `/api/v1/agent-hooks` (2s or 100 events), dispatches extracted `PullRequestURLs` to `/api/v1/cc/session-pull-requests` (never sends raw tool output), retries `~/.shelltime/agent-hooks.pending.jsonl` every 30m (`flock` `agent-hooks.pending.lock`, ≤50ms wait). |
| **Usage sync (10m)** | `daemon/usage_sync.go`, `daemon/cc_info_timer.go`, `daemon/*_usage_sync.go` | Runs only while each tool is active (`usageSyncInterval`): Claude Code (`/api/v1/anthropic-usage`, OAuth from macOS Keychain or `~/.claude/.credentials.json` + statusline cache), Codex (`/api/v1/codex-usage`), Grok Build (`/api/v1/cursor-usage` + `/api/v1/cc/backfill`), Antigravity (`agy usage --json` → `/api/v1/antigravity-usage` + SQLite DB scan → `/api/v1/cc/backfill`). |
| **Project migration** | `daemon/project_migration.go`, `model/project_migration.go` | One-time startup migration mapping folder projects to git repos (writes `~/.shelltime/project-repositories.v1` only when `Complete`; skipped in `aiCloudOnly`). Manual trigger: `shelltime cc projects`. |
| **Log cleanup** | `daemon/cleanup_timer.go` | 24h periodic oversized log cleanup. |

### Shell Hooks & Command Store
- **Zsh fast path** (`model/hooks/zsh.zsh`): Writes `track_pre`/`track_post` directly to `/tmp/shelltime.sock` via `zsh/net/socket` (~0.2ms), falling back to `shelltime track` when no daemon is running or on lines containing `vault` + `value`. Keep its wire format in sync with `daemon.SendTrackEvent` (`daemon/zsh_hook_test.go`).
- **Bash & Fish**: When `/tmp/shelltime.sock` exists (Bash 5.0+ with `$EPOCHREALTIME`), hooks run one background `shelltime track -p=both` (`track_run` socket message, ~0.3–0.8ms); otherwise foreground `pre`/`post`.
- **Txt store** (`~/.shelltime/commands/{pre,post,cursor}.txt`, `model/store_file.go`):
  - Always append via the store / `DoSavePre` / `DoUpdate`, and **rewrite only through `fileStore.compact`** (shared by `gc` and daemon `Prune`).
  - Uses advisory `flock` (`commands/store.lock`, 200ms wait) plus a pre-rename re-read check (`ErrCommandStoreBusy` / `ErrCommandStoreChanged`).
  - `cursor.txt` uses the latest timestamp (`parseLastCursor`), never just the last line.
  - **Do not expire unmatched `pre` entries by age**, and **do not remove `BuildTrackingData`'s unmatched-post skip** (it prevents stray posts from pre-0.1.94 hook scripts from uploading).
- **Bolt store** (`storage.engine: bolt`): Daemon-owned due to bbolt's exclusive file lock.

### AI Telemetry (OTEL & Backfill)
- **Token counts**: Send what the server expects per client type. Codex input is forwarded raw, cache reads and writes included. Claude Code input is already uncached. Grok Build input is converted with `model.UncachedInputTokens`, live and in backfill; skip it and cached tokens are counted and priced twice.
- **Grok Build** (`daemon/aicode_otel_grok.go`): `normalizeGrokEvent` also unwraps `<user_query>` (the server drops a prompt that is only an XML element) and reads the session's folder from `$GROK_HOME`, since its telemetry carries none.
- **Install commands** edit the user's own config files: change only ShellTime's managed keys (`grokOtelManagedSettings` and its Codex and Claude counterparts) and keep everything else.
- **Ports**: `cc`, `codex`, and `grok install` always write the default ports, so a custom `grpcPort`/`httpPort` drops that usage (`shelltime doctor` reports it).

### Privacy Filters
- **Data masking** (`model.MaskSensitiveTokens`) masks secrets by shape (`model/secret_mask.go`: JWTs, private keys, provider key prefixes, URL passwords) and by what they are given to (`model/secret_mask_words.go`: secret-named variables, flags, headers and JSON fields, and the short flags of known programs), reading the line with the vault lexer. It covers tracked commands and agent hook events, **not** Claude Code, Codex and Grok Build OTEL or backfill. It is best effort: never document it as catching every secret. Keep it linear and idempotent, keep references (`$VAR`, `$(…)`) readable, and add a case to `secret_mask_test.go` with every new rule.
- **Hook events** pass through `model.ApplyAgentHookPrivacy` (exclude → vault redaction → masking → `agentHooks.sendContent`) before they are sent or written to the pending file.

### Git Repository Resolution & Agent Hooks
- **Git repos** (`model/git_repository.go`): `GitRepositoryResolver` resolves `origin` → `upstream` → first remote via `git` (`LC_ALL=C`, 2s budget, deduped goroutines to survive hung mounts) and canonicalizes to `https://<host>/<path>` (`vcs.repository.url.full`). `aiCodeOtel.sendRepository: false` disables resolution, strips the attribute, and skips migration.
- **Agent hooks** (`agenthook/`, `commands/agent_hooks_install.go`, `commands/hook_ingest.go`):
  - Installs self-contained POSIX sh hooks into repo (`.cursor/hooks.json`, `.agents/hooks.json`) or `--global` (`~/.cursor/hooks.json`, `~/.gemini/config/hooks.json` group `shelltime-global`). Refuses Windows, home directory as project root, and non-strict JSON / BOM / comments. Never register `PreToolUse`.
  - `hook-ingest` **must** write `agenthook.PassThrough` to stdout exactly once (even on panic) and exit 0.
  - Grok Build's terminal UI also runs `.cursor/hooks.json`: `hook-ingest` skips events with `GROK_HOOK_EVENT` set when its own OTEL reaches the daemon (`grokReportsToDaemon`), so nothing is counted twice.
  - Project hooks yield to active global hooks locally (`YieldToUserHooks`), except in cloud sessions.
  - Antigravity remote agents (`JULES_SESSION_ID`) invoke `hook-ingest --agent agy --event ShellCommand` and persist a per-VM session UUID in `~/.shelltime/agy-remote-session`.

### Vault
- **Files**: `commands/vault*.go`, `model/api_vault.go`, `model/vault_caller.go`, `model/vault_redact.go`.
- **Items**: Names normalized via `model.NormalizeVaultName` (ASCII uppercase). Values ≤32 KiB; files ≤256 KiB. Always send `encoding` (`text` or `base64`; `.p12`/`.pfx` forced `base64` with DER `0x30` check).
- **File writes** (`get -o`, `export -o`): Validate target paths/flags before fetching secrets; write mode `0600` using atomic temp-file rename on `--force`.
- **Caller header** (`X-ShellTime-Caller`): Fast local metadata (env, `/proc` or single `ps` ≤300ms, git ≤800ms), capped under 8 KiB via `vaultCallerDropOrder`.
- **Redaction invariant**: `model.RedactVaultValue` (and agent/OTEL/backfill wrappers) redacts `--value` across shell syntax and JSON on every recording path (`track`, `sync`, `hook-ingest`, daemon OTEL, backfill). Keep it cheap — it runs on every tracked command and short-circuits when `-value` is absent.

## Release & CI

- **Release pipeline**: Release-Please (patch bumps) + GoReleaser v2.20+ (`.goreleaser.yaml`, `.github/workflows/release.yaml`), with Quill macOS signing/notarization, Syft SBOMs, and `actions/attest` provenance.
- **Reproducibility**: Keep new builds/archives on shared YAML anchors (`*build`, `*entry_info`, `*file_info`); `main.date` is the commit date, not build time.
- **Clean build order**: `release.yaml` runs `mockery` for tests, then `git clean -fdX` before GoReleaser so generated mocks are never compiled into release binaries. Preserve this ordering for any generated files.
- **Release Check**: `perf/release.sh` + `perf/cmd/releasereport` diff base vs. head snapshot releases on release-config PRs. Add new release feature detectors in `perf/cmd/releasereport/features.go`.

## Conventions

- **Commits**: Conventional Commits with scope (`fix(daemon): ...`, `feat(commands): ...`, `refactor(model): ...`, `docs(readme): ...`).
- **Command output**: Short. One line per result with its path (`tildePath`), then the next step; no "Starting..." lines before quick work, and no explanations that belong in `docs/`. A command that starts sending content says so in one line with a link (`printInstallEnding`).
- **Docs**: Update `README.md` and `docs/` in the same commit when commands, config, or integrations change.
- **Encryption**: Requires daemon mode and a token with encryption capability; fails closed on key/crypto errors.