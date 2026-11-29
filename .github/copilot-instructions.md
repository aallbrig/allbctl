# Development Expectations

The authoritative guides are `CONTRIBUTING.md` (gates, lint policy, JSON
output contract, commit conventions) and `CLAUDE.md` (verification harness,
issue workflow). This file is the short version for coding assistants.

## Coding Process

All code development follows Test-Driven Development (TDD):

1. Write failing tests first
2. Write production code iteratively to pass the tests
3. Refactor as needed while keeping tests passing
4. Ensure all tests pass before completing work

Tests use fixed sample inputs and fakes; they must not depend on what is
installed on the host.

## Task is the entrypoint

Every build, test and quality target is a [Task](https://taskfile.dev)
target (`Taskfile.yml` plus `taskfiles/*.yml`). The `Makefile` only forwards
to Task. Run `task --list` for everything.

| When | Command |
|---|---|
| One-time setup (tools, git hooks) | `task tools:install` then `task setup` |
| Build `bin/allbctl` with version info | `task build` |
| Install to `$GOPATH/bin` | `task install` |
| Format | `task fmt` (check: `task fmt-check`) |
| Lint (strict, no exemptions) | `task lint-go`, `task lint-shell`, `task lint-actions` |
| Fast unit tests | `task test:short` |
| Unit tests with the race detector | `task test` |
| End-to-end CLI tests against the built binary | `task test:acceptance` |
| Known vulnerabilities | `task vuln` |
| **Before pushing**: every gate CI runs | `task ci` (fast subset: `task ci:fast`) |

`go run . <command>` runs the CLI while developing.

## Go-Specific Requirements

- All Go code has tests; the coverage floor is enforced by `task test:cover`.
- `.golangci.yml` applies to every file. If the config and the code
  disagree, change the code; do not add exclusions or bare `//nolint`.
- External commands go through `pkg/proc` (never `exec.Command` directly),
  directory walks through `pkg/fsscan`, and anything credential-shaped
  through `pkg/redact` before it is printed.
- A new command or flag needs a case in `test/acceptance`.
- Never run `allbctl update` without `--dry-run`, or `allbctl bootstrap
  install` / `bootstrap reset`, as part of testing: they change the machine.
  Test them with fakes.
- Commits follow Conventional Commits (enforced by the `commit-msg` hook).
  Do not bypass hooks.
- This repository is public: no secrets, tokens, real hostnames, account IDs
  or personal paths anywhere.

## Documentation

### README.md
- New functionality must be documented in README.md
- When changing behavior, check whether README.md needs updating
- Document what users can observe, not internal implementation

### Hugo site
User documentation lives in `hugo/site/content/docs/`:

```
hugo/site/content/docs/
├── getting-started/     # installation
├── commands/            # commands overview
├── status/              # one page per `allbctl status` subcommand
├── bootstrap/           # bootstrap status / install / reset
├── json-output/         # the --output json contract
└── reference/           # GENERATED from the cobra command tree; do not edit
```

Update the page of a command when its behavior, flags or output change.

```bash
task gen-docs      # regenerate reference/ after changing commands, flags or help text
task gen-schemas   # republish the JSON output schemas after changing schemas/output/
task docs-check    # what CI runs: fails when either is stale
```

Preview the site with `cd hugo/site && hugo server`. It deploys through the
"Deploy Hugo Site to GitHub Pages" workflow.

### JSON output
`--output json` is a public contract (`pkg/output`, `schemas/output/`).
Changes are additive only; see "Changing the JSON output" in
`CONTRIBUTING.md` for the schema, golden-file and docs steps.

### Design and research notes
Place them in `docs/` (typically `docs/design/` or `docs/research/`) and
prefix the file name with a UTC timestamp, `YYYYMMDD_HHMMSS_UTC_`, so files
sort chronologically.

## Windows Cross-Platform Validation

CI runs the unit and acceptance tests on Linux, macOS and Windows. Before
relying on that, cross-check locally:

```bash
GOOS=windows go vet ./... && GOOS=linux go vet ./...
```

A Vagrant-managed Windows 10 VM (`windows10` in the `Vagrantfile`) is
available for trying the real binary; see `test/windows-vm-test.md`.

```bash
task vagrant-test-windows   # cross-compile, boot the VM, run the smoke tests
vagrant halt windows10
```
