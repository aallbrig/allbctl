# Security Policy

## Supported versions

Only the latest release receives fixes. allbctl is pre-1.0; upgrade to the
newest version before reporting.

## Reporting a vulnerability

Please do **not** open a public issue for a security problem.

Report it privately through GitHub: **Security → Report a vulnerability** on
this repository (GitHub private vulnerability reporting). Include what you
ran, what happened, and the output of `allbctl version`.

You can expect an acknowledgement within a week. Fixes ship as a patch
release with the advisory published afterwards.

## What counts

allbctl reads a lot of host state and prints it, and its output is routinely
pasted into issues and shared screens. In scope, for example:

- a credential, token or secret appearing in output, logs or telemetry;
- a command that modifies or deletes user data it should only inspect;
- a way to make allbctl execute something other than the fixed tools it
  probes (for example through a crafted file name, environment variable or
  repository);
- a compromised or tampered release artifact.

## How releases are protected

- Every change passes `gitleaks`, `gosec` and `govulncheck` in CI.
- GitHub Actions are pinned to commit SHAs and run with least-privilege
  tokens.
- Release archives ship with `SHA256SUMS` and signed build provenance:

  ```bash
  gh attestation verify allbctl-linux-amd64.tar.gz --repo aallbrig/allbctl
  ```
