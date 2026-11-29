#!/usr/bin/env bash
# Pre-commit Go gate: staged .go files must be formatted, and the packages
# they live in must pass golangci-lint. No-op when no Go files are staged.
set -euo pipefail

staged=()
while IFS= read -r -d '' f; do
  staged+=("$f")
done < <(git diff --cached --name-only --diff-filter=ACMR -z -- '*.go')

if [ "${#staged[@]}" -eq 0 ]; then
  echo "SKIP — no staged Go files"
  exit 0
fi

unformatted=$(golangci-lint fmt --diff "${staged[@]}" 2>&1 || true)
if [ -n "$unformatted" ]; then
  echo "FAIL — staged Go files are not formatted (run: task fmt):" >&2
  echo "$unformatted" >&2
  exit 1
fi

# Lint each affected package once. Parallel runners are allowed so commits
# from several worktrees at the same time do not fail on the linter lock.
pkgs=$(printf '%s\n' "${staged[@]}" | xargs -n1 dirname | sort -u | sed 's|^|./|')
# shellcheck disable=SC2086 # intentional word splitting: one arg per package dir
golangci-lint run --allow-parallel-runners $pkgs
go mod tidy -diff
echo "PASS — Go format, lint and go.mod tidy"
