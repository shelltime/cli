# `shelltime track` performance tests

The shell hooks (`model/hooks/`) run `shelltime track` in the foreground before
and after **every** command, so its latency sits directly between the user and
their next prompt. The benchmarks here exec the real binary, with the same flags
the zsh hook passes, in an isolated `$HOME`. That measures what users feel:
exec, Go runtime and package init, `main`'s config read and telemetry setup,
then the track logic.

This directory is its own Go module, so `golang.org/x/perf` never takes part in
version selection for the shipped binaries, and the root `go test ./...` skips
it.

## Scenarios

| Benchmark | What it measures |
|---|---|
| `Startup/floor` | Runs `true`, not shelltime: the runner's fork/exec cost. Base and head run the same thing, so this row is an A/A check of runner noise |
| `Startup/version` | `shelltime --version`: process start, init, config read, no command logic |
| `Track/daemon/pre`, `/post` | The default install. A fake daemon listens on `/tmp/shelltime.sock`; track sends it the event and returns |
| `Track/direct/pre` | No daemon. track appends to `~/.shelltime/commands/pre.txt` |
| `Track/direct/post` | No daemon, below the flush threshold. track appends to `post.txt` and reads the whole store (500 synced pairs) to decide whether to sync |
| `Track/direct/post-sync` | The post that reaches `flushCount` and sends the batch to a local fake API (once every 10 commands in direct mode) |

Every scenario checks that the binary really took its path: the fake daemon got
one event per run, the store grew, the API got one batch per run, and
`log.log` holds no errors. `track` always exits 0, so without these checks a
broken run would just look fast. A failed check fails that scenario only, and
the report shows it as ❌.

Besides wall time (`sec/op`), each scenario reports per-exec user and sys CPU,
p50/p95 wall time and peak RSS of the child process.

On Linux the direct post path execs `lsb_release`. On Ubuntu that is a Python
script that adds tens of noisy milliseconds, so the harness puts a shell stub
with the same output first in `PATH`. Set `SHELLTIME_BENCH_REAL_OSINFO=1` to
measure the real one.

## Running locally

```sh
# Benchmark the current tree (builds ./cmd/cli once)
go -C perf test -run '^$' -bench . -benchtime 50x -count 5

# Benchmark a specific binary
SHELLTIME_BENCH_BIN=/path/to/shelltime go -C perf test -run '^$' -bench . -benchtime 50x

# Reproduce the CI comparison: base commit vs the working tree, uncommitted changes included
perf/compare.sh origin/main
ROUNDS=4 ITERS=30 perf/compare.sh HEAD~1 HEAD /tmp/perf   # quicker, explicit head and output dir
```

The `Track/*` scenarios are skipped while a real shelltime daemon owns
`/tmp/shelltime.sock`, which is the usual state of a developer machine: the
daemon would receive the fake commands. Stop the daemon to run them. The socket
path is fixed in the CLI, so it cannot be redirected.

## In CI

`.github/workflows/perf.yaml` runs on every pull request to `main`, every push
to `main` and on demand. It compares:

- a pull request against the commit it is merged onto (`HEAD^1` of the merge commit),
- a push to `main` against the previous `main` tip (`github.event.before`).

`compare.sh` builds both binaries with identical flags (`CGO_ENABLED=0
-trimpath -buildvcs=false -ldflags "-s -w"`). If they come out byte-identical,
for example on a docs-only change, it skips the run, unless the harness itself
changed. Otherwise it compiles the harness once from head and runs it against
both binaries in 10 rounds of 100 execs per scenario. The rounds alternate in
ABBA order on the same runner, so drift and noise hit both sides alike.

The report goes to the job summary and, on pull requests from this repository,
to a single comment that later runs update. Fork pull requests get a read-only
token, so they only get the summary.

### Reading the report

Values are medians across rounds, with a 95% confidence interval. A scenario is
flagged ⚠️ when it is **more than 10% slower, more than 0.25 ms slower and
significant (Mann-Whitney U, p < 0.05)**. The absolute floor keeps
sub-millisecond scenarios from flagging on scheduler jitter. ~ means no
significant difference. 🚀 is the same rule in the other direction.

If `Startup/floor` itself moved significantly, the headline says the runner was
noisy. Treat small changes in that run with care.

A regression never fails the check. It shows up as ⚠️ in the report and as a
warning annotation on the run. Rerun the job if you suspect noise, or reproduce
it locally with `compare.sh`. To tune the gate, change `THRESHOLD` in the
workflow, or `-min-delta` in `cmd/perfreport`.

# Release check

`perf/release.sh` compares the GoReleaser release of two commits:

```sh
perf/release.sh origin/main                     # the base against HEAD (committed changes only)
ROUNDS=1 COLD_ROUNDS=0 STARTUP_RUNS=20 perf/release.sh origin/main HEAD /tmp/release   # quick
```

It needs `goreleaser` (v2.20+) and `syft` on `PATH`. Each commit is checked out
twice, at different paths, in temporary worktrees. `cmd/releasereport` then:

1. runs `goreleaser check` on both configurations and reads which release
   features each one turns on (`features.go`: a detector per feature, with the
   GoReleaser version that introduced it and its docs link);
2. runs one untimed `goreleaser release --snapshot --clean` per side, then
   `COLD_ROUNDS` timed ones with an empty Go build cache and `ROUNDS` with a
   warm one, alternating base and head in ABBA order. Each build's log lines
   are timestamped, which gives the time of every GoReleaser pipe (building
   binaries, archives, SBOMs, ...);
3. reads `dist/artifacts.json` of the last build: every binary, archive, SBOM,
   checksum file and the Homebrew cask, with sizes and SHA-256s;
4. builds each commit again from its second checkout and compares the hashes:
   an artifact that comes out byte-identical is reproducible;
5. execs the binaries built for the host (`shelltime --version`,
   `shelltime-daemon --version`) `STARTUP_RUNS` times per side, in alternating
   blocks, in a fresh `$HOME`;
6. writes `report.html` (one self-contained file: inline CSS and SVG charts, no
   scripts, dark and light), `report.md` (the summary), `results.json` (every
   number; `releasereport -render results.json -out DIR` redraws the report
   without building again) and every GoReleaser log under `logs/`.

Snapshot builds publish nothing, skip the release notes and never notarize, so
release secrets are never needed: the check sets the ones the configuration
reads to empty values or dummies. Build times and the startup numbers are
compared with medians and Welch's t-test; with a handful of rounds only a clear
difference is significant. The check fails only when the head's configuration
is invalid or its snapshot release fails.

## In CI

`.github/workflows/release-check.yaml` runs on pull requests that touch the
release configuration (`.goreleaser.yaml`, `release.yaml`), the module
(`go.mod`, `go.sum`) or the check itself, and on demand. It installs GoReleaser
with `goreleaser-action` and Syft, renders the PR description through GitHub's
markdown API (shown at the top of the report), runs `release.sh` with 5 warm
rounds, and publishes the HTML report in two places:

- the PR's **Artifacts** tab, as the HTML artifact *Release check*
  (`perf/pr-artifact.sh`, `PUT /repos/{owner}/{repo}/pulls/{n}/artifacts/{name}`
  with `type: embedded_html`; see GitHub's
  [pull request artifacts](https://docs.github.com/en/pull-requests/how-tos/review-pull-requests/adding-artifacts-to-a-pull-request)).
  Each run adds a version of the same artifact, tied to the PR's head commit,
  so the tab shows the report for the head under review. Pull request artifacts
  are a public preview: a reader enables *Pull Request Artifacts* under Feature
  preview to see the tab, and a refused publish is a warning, not a failure.
  The report opens its links in a new tab, since the Artifacts tab shows it
  embedded;
- an **unzipped workflow artifact** (`actions/upload-artifact@v7` with
  `archive: false`), which GitHub serves as is, so its link opens the report in
  the browser for everyone. Its name carries the commit and the run attempt,
  since a re-run can't replace an artifact of the same name.

`results.json`, the summary, the configuration diff and the logs go to a
regular zipped artifact. The summary, with the link to the report, goes to the
job summary and to a sticky PR comment (`perf/comment.sh`, found by its first
line). Fork pull requests get a read-only token, so they get neither the PR
artifact nor the comment, only the summary and the workflow artifacts.

To publish a report by hand (for example one drawn again with
`releasereport -render results.json -notes notes.html -out DIR`):

```sh
GITHUB_REPOSITORY=shelltime/cli perf/pr-artifact.sh 123 "Release check" DIR/report.html "$(git rev-parse HEAD)"
```
