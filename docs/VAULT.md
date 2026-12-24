# ShellTime Vault

ShellTime Vault stores encrypted secrets and small files on the ShellTime server, accessible from the CLI, scripts, containers, and the web dashboard.

## Naming & Storage Rules

- **Names**: Letters, digits, and underscores, starting with a letter. Names are stored in uppercase and matched case-insensitively (`openai_api_key` and `OPENAI_API_KEY` refer to the same item).
- **Values**: Up to **32 KiB** of text (API keys, tokens, passwords).
- **Files**: Up to **256 KiB**.
  - Text files (`.p8`, `.pem`, `.env`, `.json`, etc.) are stored as UTF-8 text.
  - Binary files (`.p12`, `.pfx`, `.jks`, etc.) are stored as raw bytes (transferred as base64).
- **Version history**: Every update, restore, or delete preserves the previous version for **90 days** (up to 10 versions per item).

## Commands

| Command | Description |
|---------|-------------|
| `shelltime vault ls [search]` | List items (masked); alias `list`. Filter with `--tags a,b`, or output `--format json` |
| `shelltime vault set --name=NAME` | Create or update an item |
| `shelltime vault get NAME` | Show an item (masked unless `--full`) or save it to a file (`-o PATH`) |
| `shelltime vault run [picks] -- CMD` | Run `CMD` with selected secrets injected as environment variables |
| `shelltime vault export [picks]` | Output selected secrets as `.env`, shell exports, or JSON |
| `shelltime vault podman-sync [picks]` | Register selected secrets in Podman and print `--secret` flags |
| `shelltime vault rm NAME` | Delete an item (alias `delete`; prompts interactively, requires `--yes` in scripts) |
| `shelltime vault history NAME` | List up to 10 previous versions (`--format json`) |
| `shelltime vault restore NAME [VER]` | Restore a specific version (defaults to latest) or recover a deleted item |
| `shelltime vault deleted` | List deleted items still within the 90-day recovery window (`--format json`) |
| `shelltime vault logs [NAME]` | Show the access log (`--details`, `--limit`, `--before ID`, `--actions`, `--format json`) |

## Common Workflows

### Setting values and files

```bash
# Interactive hidden prompt (recommended — keeps the value out of shell history)
shelltime vault set --name=OPENAI_API_KEY --tags=prod,ai

# Pipe from clipboard or another command
pbpaste | shelltime vault set --name=OPENAI_API_KEY

# Update only description or tags (does not read stdin unless `--value -` is passed)
shelltime vault set --name=OPENAI_API_KEY --description="Production key" --tags=prod

# Store a file (content type is detected from extension unless `--content-type` is set)
shelltime vault set --name=APNS_KEY --file=./AuthKey.p8
```

> **Note:** ShellTime redacts `--value=…` arguments before storing or uploading commands (including across AI coding agent hooks, OTEL, and backfills), but your shell's own local history file still records command-line arguments. Prefer piping or interactive prompts for sensitive values.

### Reading and saving items

```bash
# Show masked preview in terminal
shelltime vault get OPENAI_API_KEY

# Capture raw value in a script (piped output without --full is masked with a warning on stderr)
export OPENAI_API_KEY=$(shelltime vault get OPENAI_API_KEY --full)

# Save to disk with mode 0600 (binary files are decoded back to raw bytes)
shelltime vault get APNS_KEY -o ./AuthKey.p8          # pass a directory to keep original filename
shelltime vault get APNS_KEY -o ./AuthKey.p8 --force  # overwrite existing file safely
```

### Running commands & exporting

Selection flags (`NAME...`, `--names A,B`, `--tags a,b`, `--prefix P`, `--all`) narrow each other when combined.

```bash
# Inject secrets into a process without writing them to disk (exits with the command's exit code)
shelltime vault run --tags prod -- npm start

# Write file items to a private temp directory (deleted on exit) and set env vars to their paths
shelltime vault run --names APNS_KEY --file-paths -- ./deploy.sh

# Export as dotenv (default), shell exports, or JSON
shelltime vault export --tags prod                     # .env format
eval "$(shelltime vault export --tags prod --format shell)"
shelltime vault export --prefix DB_ --format json -o secrets.json
```

## Podman Secrets

`shelltime vault podman-sync` registers one Podman secret per selected item using Podman's `shell` driver (Podman 4+). Podman stores only the secret name and lookup command (`shelltime vault podman-lookup NAME`), fetching the value from ShellTime when the container needs it.

```bash
# Quick usage
podman run $(shelltime vault podman-sync --tags prod) my-image

# Safe script usage (fails fast if sync fails; works in both bash and zsh)
flags=($(shelltime vault podman-sync API_KEY DB_URL)) || exit 1
podman run "${flags[@]}" my-image
```

Key details:
- **Secret types**: `--type env` (default) injects an environment variable on every container start; `--type mount` mounts `/run/secrets/NAME` at container creation (with raw bytes for binary files). Syncing an existing item with a different type updates it for all containers using that secret.
- **Ownership & safety**: ShellTime labels its secrets with `io.shelltime.vault` and refuses to overwrite unlabeled Podman secrets of the same name unless `--force` is passed. All items are validated before any secret is modified.
- **User context**: Lookups run non-interactively as the user invoking `podman`, using that user's `~/.shelltime` token (`sudo podman` reads root's `~/.shelltime`).
- **Rate limits & audit**: Each container lookup counts as a `reveal` in your access log and toward the vault's 60 reads/minute limit (watch out for crash-looping containers with many secrets).
- **Container runtime files**: While a container exists, Podman holds the resolved secret in its runtime config or mounted file. Use `--rm` or `podman rm` to clean up.
- **Remote Podman (`podman machine` / `podman --remote`)**: Remote VMs cannot execute host `shelltime`, so `podman-sync` refuses them by default. Pass `--store-values` to create standard Podman secrets with stored values instead (re-run `podman-sync --store-values` after rotating values).

## Access Logs & Security Alerts

Every vault read and write is logged with timestamp, action, channel (CLI, API, web, apps), client version, machine, IP/location, and — when run from the CLI — local execution context (OS user, AI coding agent & session, parent process chain, working directory, git repository, CI run, and terminal).

- Run `shelltime vault logs [NAME]` to inspect activity (`--details` includes process chain, folder, repo, CI run, and token; filter with `--actions read,reveal,restore`, `--limit`, `--before ID`).
- ShellTime sends a notification whenever your vault is accessed from a machine, token, or location not seen in the last 90 days.

## Direct HTTP API

Scripts can also fetch secrets directly with an API token that has the `vault:read` [permission](CONFIG.md#token-permissions). Create one that does nothing else under **Settings › API Tokens** on the web, starting from **Secrets reader**:

```bash
# JSON response with full value
curl -H "Authorization: CLI $SHELLTIME_TOKEN" \
  "https://api.shelltime.xyz/api/v1/vault/OPENAI_API_KEY?full=true"

# Raw value or file bytes
curl -H "Authorization: CLI $SHELLTIME_TOKEN" \
  "https://api.shelltime.xyz/api/v1/vault/OPENAI_API_KEY/raw"
```
