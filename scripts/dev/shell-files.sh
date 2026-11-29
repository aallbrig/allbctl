#!/usr/bin/env bash
# Prints every tracked shell script, one per line: *.sh files plus the
# extension-less hook shims in githooks/. Used by `task lint-shell`.
set -euo pipefail

git ls-files -- '*.sh' 'githooks/*'
