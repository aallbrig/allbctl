#!/usr/bin/env bash
# Fails when the given paths differ from what is committed: modified,
# deleted or (unlike `git diff --exit-code` alone) new and untracked files.
# Run it right after a generator to check that its output was committed.
#
# Usage: check-generated.sh <path>...
set -euo pipefail

if [ "$#" -eq 0 ]; then
  echo "usage: check-generated.sh <path>..." >&2
  exit 2
fi

changes=$(git status --porcelain -- "$@")
if [ -n "$changes" ]; then
  echo "FAIL — generated files are out of date; regenerate and commit them:" >&2
  echo "$changes" >&2
  git --no-pager diff -- "$@" >&2 || true
  exit 1
fi
echo "PASS — generated files are in sync"
