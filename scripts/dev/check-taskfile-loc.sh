#!/usr/bin/env bash
# Fails if any Taskfile (root or taskfiles/*.yml) exceeds the given line
# budget. Keeps task definitions split into small, single-purpose files.
#
# Usage: check-taskfile-loc.sh [max-lines]   (default 500)
set -euo pipefail

max="${1:-500}"
status=0

for f in Taskfile.yml taskfiles/*.yml; do
  [ -f "$f" ] || continue
  lines=$(wc -l <"$f" | tr -d ' ')
  if [ "$lines" -gt "$max" ]; then
    echo "FAIL — $f has $lines lines (max $max); split it into taskfiles/" >&2
    status=1
  fi
done

[ "$status" -eq 0 ] && echo "PASS — all Taskfiles are within $max lines"
exit "$status"
