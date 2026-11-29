#!/usr/bin/env bash
# Claude Code PostToolUse hook for Edit/Write/MultiEdit.
#
# Gives the agent immediate, file-scoped feedback instead of letting problems
# accumulate until the pre-commit hook:
#   *.go                  -> format in place (gofmt + goimports), then vet the package
#   *.sh, githooks/*      -> shellcheck
#   Taskfile / taskfiles  -> 500-line budget
#   .github/workflows/*   -> actionlint
#
# Exit 2 feeds stderr back to the agent as something to fix. Missing tools
# are skipped silently so the hook never blocks work on a partial toolchain.
set -uo pipefail

command -v jq >/dev/null 2>&1 || exit 0
file=$(jq -r '.tool_input.file_path // empty' 2>/dev/null) || exit 0
[ -n "$file" ] && [ -f "$file" ] || exit 0

# Work from the checkout that owns the file. That is usually the project
# directory, but an agent in a git worktree edits files in a different
# checkout, and Go tooling must run inside that one.
root=$(git -C "$(dirname "$file")" rev-parse --show-toplevel 2>/dev/null) || exit 0
cd "$root" || exit 0

case "$file" in
  "$root"/*) rel="${file#"$root"/}" ;;
  *) exit 0 ;;
esac

have() { command -v "$1" >/dev/null 2>&1; }
problems=""
note() { problems="${problems}${1}"$'\n'; }

case "$rel" in
  *.go)
    if have golangci-lint; then
      golangci-lint fmt "$rel" >/dev/null 2>&1 || true
    elif have gofmt; then
      gofmt -w "$rel" >/dev/null 2>&1 || true
    fi
    if have go; then
      if ! out=$(go vet "./$(dirname "$rel")/" 2>&1); then
        note "go vet failed for ./$(dirname "$rel"):"$'\n'"$out"
      fi
    fi
    ;;
  *.sh | githooks/*)
    if have shellcheck; then
      if ! out=$(shellcheck --severity=style "$rel" 2>&1); then
        note "shellcheck findings in $rel:"$'\n'"$out"
      fi
    fi
    ;;
esac

case "$rel" in
  Taskfile.yml | taskfiles/*.yml)
    if ! out=$(scripts/dev/check-taskfile-loc.sh 500 2>&1); then
      note "$out"
    fi
    ;;
  .github/workflows/*.y*ml)
    if have actionlint; then
      if ! out=$(actionlint "$rel" 2>&1); then
        note "actionlint findings in $rel:"$'\n'"$out"
      fi
    fi
    ;;
esac

if [ -n "$problems" ]; then
  printf '%s' "$problems" >&2
  exit 2
fi
exit 0
