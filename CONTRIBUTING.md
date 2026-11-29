# Contributing to allbctl

allbctl targets **Linux, macOS, WSL and Windows**. Everything below works the
same on all four (on native Windows, run it from Git Bash).

## One-time setup

```bash
task tools:install   # pinned golangci-lint, govulncheck, gitleaks, actionlint
task setup           # installs the git hooks and checks your toolchain
```

You also need [Task](https://taskfile.dev/installation/), `shellcheck` and
`check-jsonschema` (`pipx install check-jsonschema`). `task tools:doctor`
tells you what is missing.

## Daily loop

```bash
task dev             # tmux session: one live pane per quality gate (macOS/Linux/WSL)
task build           # bin/allbctl with version info
task test:short      # fast unit tests
task ci              # every gate CI runs, in order
task --list          # everything else
```

`make <target>` still works, but the Makefile only forwards to Task.

## The verification harness

The same `task` targets back every layer, so they cannot drift apart:

| Layer | When | What runs |
|---|---|---|
| Claude Code hooks (`.claude/`) | after every agent edit | format + `go vet` (Go), shellcheck, actionlint, Taskfile size; blocks `--no-verify` and force-push to `main` |
| `pre-commit` hook | `git commit` | staged-file hygiene, gitleaks on staged changes, formatting, strict lint of touched packages, `go mod tidy` |
| `commit-msg` hook | `git commit` | [Conventional Commits](https://www.conventionalcommits.org/) |
| `pre-push` hook | `git push` | `task ci:fast` — lint, build, unit tests, secret scan |
| GitHub Actions | PR / push to `main` | `task ci` gates on Linux, tests + acceptance on Linux/macOS/Windows, govulncheck, cross-compile, Docker build |

### Gates

| Gate | Command |
|---|---|
| Formatting (gofmt + goimports) | `task fmt-check` (fix: `task fmt`) |
| Strict lint: complexity, security (gosec), correctness, style | `task lint-go` |
| Shell scripts | `task lint-shell` |
| GitHub workflows | `task lint-actions` |
| JSON Schema validation of config files | `task schema-check` |
| Unit tests, race detector | `task test` |
| Coverage threshold | `task test:cover` |
| End-to-end CLI acceptance tests | `task test:acceptance` |
| Benchmarks | `task test:bench` |
| Known vulnerabilities | `task vuln` |
| Secrets | `task secrets` |
| Generated CLI docs in sync | `task docs-check` |
| Taskfiles ≤ 500 lines each | `task taskfile-loc` |

### Lint strictness and the legacy ratchet

`.golangci.yml` enables a strict linter set, including cyclomatic complexity
(`gocyclo`/`cyclop` ≤ 15), cognitive complexity (`gocognit` ≤ 20), function
length and `gosec`. **All new code must pass it.**

Files that predate the strict config are listed, per linter, in the
"Legacy debt ratchet" block at the bottom of `.golangci.yml`. That list may
only shrink:

1. Fix the findings in a file.
2. Run `task lint-ratchet` to regenerate the block.
3. Commit both. CI runs `task lint-ratchet:check` and fails if the list is
   stale or would need to grow.

Do not add `//nolint` without a specific linter name and a reason — the
config rejects bare directives.

### Rules for code that touches the host

- Run external commands through `pkg/proc`, never `exec.Command` directly.
  It enforces a deadline and an empty stdin, so a stuck tool cannot hang
  allbctl.
- Walk directories with `pkg/fsscan`, which prunes dependency directories
  and is bounded by depth and time.
- Pass anything credential-shaped through `pkg/redact` before printing or
  logging it. allbctl output gets pasted into public issues.

## Commits and releases

Commit subjects follow Conventional Commits; the type decides the version
bump ([semver](https://semver.org/)):

| Commit type | Release |
|---|---|
| `fix`, `perf`, `refactor`, `test`, `docs`, `build`, `ci`, `chore` | patch — `task release:patch` |
| `feat` | minor — `task release:minor` |
| `!` after the type, or `BREAKING CHANGE:` in the body | major — `task release:major` |

Releases are cut from a green `main`. Pushing the tag triggers
`.github/workflows/release.yml`; check that run afterwards
(`gh run list --workflow=release.yml --limit 3`) — local gates cannot cover
the publish steps.

## Never commit

Secrets, tokens, private keys, `.env` files, real hostnames or account IDs.
The pre-commit hook and CI both run gitleaks, but they are a backstop, not a
licence. Use obviously fake values (`example.test`, `AKIAEXAMPLE…`) in tests
and docs.
