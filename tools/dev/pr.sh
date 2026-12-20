#!/usr/bin/env bash
# Fetches a pull request from GitHub, the public mirror, into the branch pr-N, and shows what it
# changes. It only reads: nothing runs, nothing is pushed.
#
#   tools/dev/pr.sh N
#
# GitHub is a mirror of Forgejo, whose push mirror overwrites it: a pull request is merged here
# and pushed to Forgejo, never merged on GitHub (md/releases.md). Read the whole diff before
# running its code or pushing pr-N to Forgejo: Forgejo CI runs every pushed branch on our runner,
# with the repository's secrets, so a change to the paths flagged below runs there as written.
# OMM8_PR_REMOTE names the GitHub remote (github by default).
set -euo pipefail

if [ $# -ne 1 ] || ! [[ $1 =~ ^[0-9]+$ ]]; then
	echo "usage: $0 PR-NUMBER" >&2
	exit 2
fi
n=$1
remote=${OMM8_PR_REMOTE:-github}
branch=pr-$n

if ! git remote get-url "$remote" > /dev/null 2>&1; then
	echo "No git remote \"$remote\". Add the GitHub repository first:" >&2
	echo "  git remote add $remote https://github.com/OWNER/omm8.git" >&2
	exit 1
fi
if [ "$(git branch --show-current)" = "$branch" ]; then
	echo "$branch is checked out: switch away before fetching it again." >&2
	exit 1
fi

git fetch --no-tags "$remote" "+pull/$n/head:$branch"
base=$(git merge-base main "$branch")

echo
echo "Commits of $branch (on main from $(git rev-parse --short "$base")):"
git log --format='  %h %an: %s' "$base..$branch"
echo
git diff --stat "$base" "$branch"

# What CI, make or the dev container run: read these line by line.
sensitive=$(git diff --name-only "$base" "$branch" -- \
	.forgejo .github .devcontainer Makefile tools lint go.mod go.sum '*.sh' | sort -u)
if [ -n "$sensitive" ]; then
	echo
	echo "Changes code that CI, make or the dev container runs. Read it before anything runs it:"
	while IFS= read -r path; do echo "  $path"; done <<< "$sensitive"
fi

echo
echo "Read it: git diff $base $branch"
echo "Then test it in the dev container (git switch $branch && make build lint test),"
echo "merge it on main and push to Forgejo. Keeping its commits as they are (fast-forward or"
echo "a merge commit) lets GitHub mark the pull request merged; after a rebase or squash, close"
echo "it with the commit's hash."
