#!/usr/bin/env bash
# Runs golangci-lint with the legacy ratchet removed, i.e. the strict config
# applied to every file. Use it while paying down legacy debt to see what a
# file still owes before its ratchet entries can be dropped.
#
# Usage: lint-strict.sh [path-filter-regex]
#   lint-strict.sh                 # all strict findings
#   lint-strict.sh 'cmd/status'    # only findings in files matching the regex
set -uo pipefail

filter="${1:-.}"
tmp=".golangci.strict-tmp.yml"
trap 'rm -f "$tmp"' EXIT

# Drop everything between the ratchet markers.
awk '
  /LEGACY-RATCHET-BEGIN/ { print; skip = 1; next }
  /LEGACY-RATCHET-END/   { skip = 0 }
  !skip
' .golangci.yml >"$tmp"

out=$(golangci-lint run -c "$tmp" --show-stats=false ./... 2>&1)
matches=$(printf '%s\n' "$out" | grep -E "^[^[:space:]]+\.go:[0-9]+" | grep -E "$filter" || true)

if [ -z "$matches" ]; then
  echo "PASS — no strict findings matching '$filter'"
  exit 0
fi

printf '%s\n' "$matches"
echo
echo "$(printf '%s\n' "$matches" | wc -l | tr -d ' ') strict finding(s) matching '$filter'"
exit 1
