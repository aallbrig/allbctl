#!/usr/bin/env bash
# Reports which developer tools are installed. Exits non-zero if a required
# tool is missing; optional tools only produce a note.
set -uo pipefail

required=(go git task golangci-lint govulncheck gitleaks shellcheck actionlint check-jsonschema python3)
optional=(gh tmuxinator tmux watchexec docker hugo jq)
status=0

for tool in "${required[@]}"; do
  if command -v "$tool" >/dev/null 2>&1; then
    printf '  ✓ %s\n' "$tool"
  else
    printf '  ✗ %s (required, see: task tools:install)\n' "$tool"
    status=1
  fi
done

for tool in "${optional[@]}"; do
  if command -v "$tool" >/dev/null 2>&1; then
    printf '  ✓ %s\n' "$tool"
  else
    printf '  - %s (optional, not installed)\n' "$tool"
  fi
done

hooks_path=$(git config --get core.hooksPath || true)
if [ "$hooks_path" = "githooks" ]; then
  echo "  ✓ git hooks installed (core.hooksPath=githooks)"
else
  echo "  ✗ git hooks not installed (run: task hooks:install)"
  status=1
fi

exit "$status"
