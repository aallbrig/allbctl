#!/usr/bin/env bash
# Validates the repo's JSON/YAML config files against JSON Schemas, fully
# offline: third-party formats use the schemas bundled with check-jsonschema,
# repo-specific formats use the schemas in schemas/.
#
# A config file with a typo'd key usually fails silently (the tool ignores
# it); schema validation turns that into a hard error.
set -euo pipefail

if ! command -v check-jsonschema >/dev/null 2>&1; then
  echo "FAIL — check-jsonschema is not installed (pipx install check-jsonschema)" >&2
  exit 1
fi

run() {
  local label="$1"
  shift
  printf '%-28s ' "$label"
  check-jsonschema "$@"
}

# The schemas themselves must be valid JSON Schema.
run "schemas/ (metaschema)" --check-metaschema schemas/*.schema.json

# The schemas of `--output json` (schemas/output/, embedded in the binary)
# and the bundle published with the docs site. The Go tests validate real
# output against them with a Go validator; here a second, independent
# implementation checks the schemas themselves and then the golden documents
# against the published bundle, which resolves every $ref without the network.
output_bundle=hugo/site/static/schemas/v1/bundle.schema.json
run "output schemas (metaschema)" --check-metaschema schemas/output/*.schema.json "$output_bundle"
run "output goldens" --schemafile "$output_bundle" pkg/output/testdata/*.golden.json

run "GitHub workflows" --builtin-schema vendor.github-workflows .github/workflows/*.y*ml
run "Dependabot" --builtin-schema vendor.dependabot .github/dependabot.yml
run "Taskfiles" --builtin-schema vendor.taskfile Taskfile.yml taskfiles/*.yml
run "docker compose" --builtin-schema vendor.compose-spec docker-compose.yml
run "tmuxinator session" --schemafile schemas/tmuxinator.schema.json .tmuxinator/*.yml
run "Claude Code settings" --schemafile schemas/claude-settings.schema.json .claude/settings.json

printf '%-28s ' "golangci-lint config"
golangci-lint config verify && echo "ok -- validation done"
