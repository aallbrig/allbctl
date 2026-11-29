#!/usr/bin/env bash
# Enforces Conventional Commits on the subject line so releases can follow
# semver mechanically:
#   fix/perf/refactor/...  -> patch     feat -> minor     "!" or BREAKING CHANGE -> major
#
# Usage: check-commit-msg.sh <path-to-commit-message-file>
set -euo pipefail

msg_file="${1:?usage: check-commit-msg.sh <commit-msg-file>}"
subject=$(grep -v '^#' "$msg_file" | head -n1)

# Let git's own generated subjects through.
case "$subject" in
  "Merge "* | "Revert "* | "fixup! "* | "squash! "* | "amend! "*) exit 0 ;;
esac

types='feat|fix|perf|refactor|test|docs|build|ci|chore|style|revert'
pattern="^(${types})(\\([a-z0-9._/-]+\\))?!?: [^ ].*"

if ! printf '%s' "$subject" | grep -Eq "$pattern"; then
  cat >&2 <<MSG
FAIL — commit subject is not a Conventional Commit:

    $subject

Expected: <type>(<optional scope>)<optional !>: <description>
Types:    ${types//|/, }
Example:  fix(status): time out external commands instead of hanging
MSG
  exit 1
fi

if [ "${#subject}" -gt 100 ]; then
  echo "FAIL — commit subject is ${#subject} characters (max 100)" >&2
  exit 1
fi
