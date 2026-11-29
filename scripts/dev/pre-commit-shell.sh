#!/usr/bin/env bash
# Pre-commit shell gate: shellcheck staged shell scripts and hook shims.
# No-op when none are staged.
set -euo pipefail

staged=()
while IFS= read -r -d '' f; do
  staged+=("$f")
done < <(git diff --cached --name-only --diff-filter=ACMR -z -- '*.sh' 'githooks/*')

if [ "${#staged[@]}" -eq 0 ]; then
  echo "SKIP — no staged shell scripts"
  exit 0
fi

shellcheck --severity=style "${staged[@]}"
echo "PASS — shellcheck"
