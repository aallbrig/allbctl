#!/usr/bin/env bash
# Fails if total statement coverage in a Go coverprofile is below a minimum.
#
# Usage: check-coverage.sh <coverprofile> <min-percent>
set -euo pipefail

profile="${1:?usage: check-coverage.sh <coverprofile> <min-percent>}"
min="${2:?usage: check-coverage.sh <coverprofile> <min-percent>}"

total=$(go tool cover -func="$profile" | awk '/^total:/ {gsub("%", "", $3); print $3}')
if [ -z "$total" ]; then
  echo "FAIL — could not read total coverage from $profile" >&2
  exit 1
fi

if awk -v t="$total" -v m="$min" 'BEGIN { exit !(t + 0 < m + 0) }'; then
  echo "FAIL — total coverage ${total}% is below the ${min}% minimum" >&2
  exit 1
fi
echo "PASS — total coverage ${total}% (minimum ${min}%)"
