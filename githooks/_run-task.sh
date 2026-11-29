#!/usr/bin/env bash
# Shared shim for the hooks in this directory: runs a task from the repo
# root, or fails with an actionable message when Task is not installed.
# Works on Linux, macOS, WSL and Git Bash on Windows.
#
# Bypass a hook in an emergency with `git commit --no-verify` /
# `git push --no-verify`; CI still enforces every gate.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

if ! command -v task >/dev/null 2>&1; then
  echo "git hook: 'task' is not installed — https://taskfile.dev/installation/" >&2
  echo "git hook: refusing to continue; the hook gates cannot run without it." >&2
  exit 1
fi

exec task "$@"
