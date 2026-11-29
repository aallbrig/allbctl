#!/usr/bin/env bash
# Claude Code PreToolUse hook for Bash commands.
#
# Blocks commands that would sidestep the repo's verification harness:
# skipping git hooks, force-pushing, or disabling the hook path. The git
# hooks and CI are the contract; an agent must fix the failure, not bypass it.
#
# Exit 2 blocks the tool call and shows stderr to the agent.
set -uo pipefail

command -v jq >/dev/null 2>&1 || exit 0
cmd=$(jq -r '.tool_input.command // empty' 2>/dev/null) || exit 0
[ -n "$cmd" ] || exit 0

deny() {
  echo "Blocked by .claude/hooks/guard-bash.sh — $1" >&2
  exit 2
}

if printf '%s' "$cmd" | grep -Eq '\bgit\b[^|;&]*\b(commit|push|merge|rebase|am)\b[^|;&]*(--no-verify|[[:space:]]-n\b)'; then
  # `git commit -n` is --no-verify; `git push -n` is only a dry run.
  if ! printf '%s' "$cmd" | grep -Eq '\bgit\b[^|;&]*\bpush\b[^|;&]*[[:space:]]-n\b' ||
    printf '%s' "$cmd" | grep -Eq -- '--no-verify'; then
    deny "do not skip git hooks (--no-verify). Fix what the hook reports instead."
  fi
fi

if printf '%s' "$cmd" | grep -Eq '\bgit\b[^|;&]*\bpush\b[^|;&]*(--force\b|--force-with-lease|[[:space:]]-f\b)[^|;&]*\b(main|master)\b'; then
  deny "do not force-push to main."
fi

# Reading core.hooksPath is fine; unsetting it or pointing it anywhere but
# githooks/ is not.
if printf '%s' "$cmd" | grep -Eq '\bgit\b[^|;&]*\bconfig\b[^|;&]*(--unset(-all)?[[:space:]]+core\.hooksPath|core\.hooksPath[[:space:]]+[^[:space:]|;&-])' &&
  ! printf '%s' "$cmd" | grep -Eq 'core\.hooksPath[[:space:]]+githooks([[:space:]]|$|[|;&])'; then
  deny "do not repoint or unset core.hooksPath; the hooks live in githooks/."
fi

exit 0
