#!/usr/bin/env bash
# Fails if any GitHub Actions workflow references a third-party action by a
# mutable ref (a tag or branch) instead of a full commit SHA. A tag can be
# moved to malicious code after review; a SHA cannot. Dependabot keeps the
# pinned SHAs (and their trailing "# vX.Y.Z" comments) up to date.
set -euo pipefail

status=0
while IFS= read -r line; do
  file=${line%%:*}
  ref=$(printf '%s' "$line" | sed -E 's/.*uses:[[:space:]]*([^[:space:]]+).*/\1/')
  case "$ref" in
    ./*) continue ;; # local action in this repo
  esac
  if ! printf '%s' "$ref" | grep -Eq '@[0-9a-f]{40}$'; then
    echo "FAIL — $file: '$ref' is not pinned to a commit SHA" >&2
    status=1
  fi
done < <(grep -Hn -E '^[[:space:]]*(-[[:space:]]+)?uses:' .github/workflows/*.y*ml)

[ "$status" -eq 0 ] && echo "PASS — every workflow action is pinned to a commit SHA"
exit "$status"
