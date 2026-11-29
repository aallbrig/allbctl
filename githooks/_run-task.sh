#!/usr/bin/env bash
# Shared shim for the hooks in this directory: runs a task from the repo
# root, or fails with an actionable message when Task is not installed.
# Works on Linux, macOS, WSL and Git Bash on Windows.
#
# Bypass a hook in an emergency with `git commit --no-verify` /
# `git push --no-verify`; CI still enforces every gate.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

# git exports GIT_DIR, GIT_INDEX_FILE, ... to hooks. Anything the gates run
# that itself calls git (the test suite creates throwaway repositories) would
# then act on THIS repository instead. HOOK_KEEP_GIT_ENV=1 keeps them for the
# pre-commit gate, which must read the index git prepared for the commit.
if [ "${HOOK_KEEP_GIT_ENV:-0}" != "1" ]; then
  # shellcheck disable=SC2046 # one variable name per word is intended
  unset $(git rev-parse --local-env-vars)
fi

if ! command -v task >/dev/null 2>&1; then
  echo "git hook: 'task' is not installed — https://taskfile.dev/installation/" >&2
  echo "git hook: refusing to continue; the hook gates cannot run without it." >&2
  exit 1
fi

exec task "$@"
