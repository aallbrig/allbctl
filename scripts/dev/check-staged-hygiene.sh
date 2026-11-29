#!/usr/bin/env bash
# Pre-commit hygiene checks on staged files: no merge-conflict markers, no
# whitespace errors, no large binaries, no files that must never be committed.
set -euo pipefail

max_bytes=$((1024 * 1024)) # 1 MiB
status=0

# Whitespace errors and leftover conflict markers in the staged diff.
if ! git diff --cached --check >/dev/null 2>&1; then
  echo "FAIL — staged changes contain whitespace errors or conflict markers:" >&2
  git diff --cached --check >&2 || true
  status=1
fi

while IFS= read -r -d '' file; do
  case "$file" in
    .env | .env.* | *.pem | *.p12 | *.pfx | *id_rsa | *id_ed25519 | *.kdbx)
      echo "FAIL — refusing to commit sensitive-looking file: $file" >&2
      status=1
      ;;
  esac

  size=$(git cat-file -s ":$file" 2>/dev/null || echo 0)
  if [ "$size" -gt "$max_bytes" ]; then
    echo "FAIL — $file is $size bytes (max $max_bytes); large files do not belong in git" >&2
    status=1
  fi
done < <(git diff --cached --name-only --diff-filter=ACMR -z)

[ "$status" -eq 0 ] && echo "PASS — staged file hygiene"
exit "$status"
