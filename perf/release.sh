#!/usr/bin/env bash
# Compare the GoReleaser release of two commits, the way the Release Check
# workflow does.
#
#   perf/release.sh <base-ref> [head-ref] [outdir]
#
# Checks out each commit twice, at different paths, builds snapshot releases
# of both in alternating rounds on this machine, and writes a self-contained
# <outdir>/report.html, a markdown summary <outdir>/report.md, the raw
# numbers <outdir>/results.json and every GoReleaser log under <outdir>/logs.
# The head defaults to HEAD: only committed changes are measured.
#
# Needs goreleaser (v2.20+) and syft on PATH.
#
# Environment:
#   ROUNDS          warm snapshot releases per side (3)
#   COLD_ROUNDS     releases per side with an empty Go build cache (1)
#   STARTUP_RUNS    execs per side of each startup scenario (200)
#   GORELEASER      the goreleaser binary (goreleaser)
#   HTML_NAME       file name of the HTML report (report.html)
#   NOTES_HTML      an HTML file describing the change, shown at the top
#   BASE_LABEL, HEAD_LABEL   how the report names the two sides
#   BASE_SHORT, HEAD_SHORT   the commits shown next to them (the short SHAs)
#   GITHUB_ACTIONS  set by Actions: errors become annotations
set -euo pipefail

usage="usage: perf/release.sh <base-ref> [head-ref] [outdir]"
base_ref=${1:?$usage}
head_ref=${2:-HEAD}
root=$(git rev-parse --show-toplevel)
out=${3:-$(mktemp -d "${TMPDIR:-/tmp}/shelltime-release.XXXXXX")}

mkdir -p "$out"
out=$(cd "$out" && pwd)
rm -rf "$out/logs"
rm -f "$out"/{results.json,report.md,config.diff} "$out/${HTML_NAME:-report.html}"

base_sha=$(git -C "$root" rev-parse --verify "$base_ref^{commit}")
head_sha=$(git -C "$root" rev-parse --verify "$head_ref^{commit}")

# Two scratch roots, so each commit's second checkout sits at another path.
scratch=$(mktemp -d "${TMPDIR:-/tmp}/shelltime-release-src.XXXXXX")
cleanup() {
	for wt in "$scratch"/*/*/; do
		[[ -d $wt ]] && git -C "$root" worktree remove --force "$wt" >/dev/null 2>&1 || true
	done
	rm -rf "$scratch"
	git -C "$root" worktree prune
}
trap cleanup EXIT

# checkout <sha> <dir>: a detached worktree, printed as a path.
checkout() {
	mkdir -p "$(dirname "$2")"
	git -C "$root" worktree add --detach --quiet "$2" "$1"
	echo "$2"
}

base_src=$(checkout "$base_sha" "$scratch/a/base")
head_src=$(checkout "$head_sha" "$scratch/a/head")
base_twin=$(checkout "$base_sha" "$scratch/twin/base")
head_twin=$(checkout "$head_sha" "$scratch/twin/head")

git -C "$root" diff --no-color "$base_sha" "$head_sha" -- \
	.goreleaser.yaml .github/workflows/release.yaml >"$out/config.diff"

notes=()
if [[ -n ${NOTES_HTML:-} && -s $NOTES_HTML ]]; then
	notes=(-notes "$NOTES_HTML")
fi

go -C "$root/perf" run ./cmd/releasereport \
	-base-src "$base_src" -base-twin "$base_twin" \
	-head-src "$head_src" -head-twin "$head_twin" \
	-goreleaser "${GORELEASER:-goreleaser}" \
	-rounds "${ROUNDS:-3}" -cold-rounds "${COLD_ROUNDS:-1}" -startup-runs "${STARTUP_RUNS:-200}" \
	-base-label "${BASE_LABEL:-${base_sha::7}}" -head-label "${HEAD_LABEL:-${head_sha::7}}" \
	-base-ref "${BASE_SHORT:-${base_sha::7}}" -head-ref "${HEAD_SHORT:-${head_sha::7}}" \
	-config-diff "$out/config.diff" ${notes[@]+"${notes[@]}"} \
	-html "${HTML_NAME:-report.html}" -out "$out" ${GITHUB_ACTIONS:+-github}
