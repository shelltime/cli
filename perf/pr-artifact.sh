#!/usr/bin/env bash
# Publish an HTML report to a pull request's Artifacts tab.
#
#   perf/pr-artifact.sh <pr-number> <name> <report.html> [commit]
#
# Pull request artifacts (public preview) are Markdown or HTML documents that
# reviewers find in the pull request's Artifacts tab. Publishing under the same
# name again adds a new version of the caller's artifact instead of another
# artifact. The commit, a full SHA, ties the version to the head it describes;
# the tab shows the version that matches the pull request's current head.
#
# Prints the artifact's number. Needs GH_TOKEN with pull-requests: write and
# GITHUB_REPOSITORY, which Actions provides.
# https://docs.github.com/en/rest/pulls/artifacts
set -euo pipefail

usage="usage: perf/pr-artifact.sh <pr-number> <name> <report.html> [commit]"
pr=${1:?$usage}
name=${2:?$usage}
report=${3:?$usage}
commit=${4:-}
repo=${GITHUB_REPOSITORY:?GITHUB_REPOSITORY is not set}

# The name is a path segment: letters, digits, spaces, '.', '-' and '_'.
encoded=$(jq -rn --arg n "$name" '$n | @uri')

args=(--method PUT "repos/$repo/pulls/$pr/artifacts/$encoded"
	-H "X-GitHub-Api-Version: 2026-03-10"
	-f type=embedded_html
	-F body=@"$report")
if [[ -n $commit ]]; then
	args+=(-f commit_oid="$commit")
fi
gh api "${args[@]}" --jq .number
