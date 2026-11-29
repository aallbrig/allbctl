---
weight: 4
bookFlatSection: true
title: "JSON Output"
---

# JSON Output

Every command that reports on the machine can print a machine-readable
document instead of text:

```bash
allbctl status --output json
allbctl status ports -o json
allbctl version -o json
allbctl bootstrap status -o json
```

`-o, --output` takes `text` (the default) or `json`. Any other value is a
usage error (exit code 2). It exists on `status` and all of its subcommands,
on `version` and on `bootstrap status`. Commands that change the machine
(`update`, `bootstrap install`, `bootstrap reset`) do not have it.

With `--output json`:

- stdout holds **exactly one JSON document followed by a newline**, and
  nothing else;
- errors and diagnostics still go to stderr, and the
  exit codes are the same as for text output. `bootstrap
  status` on a machine that is not fully configured prints its document
  *and* exits 1;
- credentials are redacted by the same rules as the text output.

## The envelope

Every document has the same six top-level fields:

```json
{
  "apiVersion": "allbctl/v1",
  "kind": "Version",
  "generatedAt": "2026-01-02T03:04:05Z",
  "allbctlVersion": "1.2.3",
  "host": { "os": "linux", "arch": "amd64" },
  "data": { "version": "1.2.3", "commit": "abc1234" }
}
```

| Field | Meaning |
|---|---|
| `apiVersion` | Version of the output contract. Always `allbctl/v1` today. |
| `kind` | Which document this is; it decides the shape of `data`. |
| `generatedAt` | When the data was gathered: RFC 3339, always UTC (`Z`). |
| `allbctlVersion` | Version of the allbctl binary that produced the document. |
| `host` | `os` and `arch` of the machine, as Go names them (`linux`, `darwin`, `windows`; `amd64`, `arm64`). |
| `data` | The report itself. |

## Kinds

| Kind | Command |
|---|---|
| `Status` | `allbctl status` |
| `StatusRuntimes` | `allbctl status runtimes` |
| `StatusPackages` | `allbctl status list-packages [manager] [--detail]` |
| `StatusProjects` | `allbctl status projects [--all\|--dirty\|--clean] [--limit n]` |
| `StatusDatabases` | `allbctl status db [database] [--detail]` |
| `StatusNetwork` | `allbctl status network` |
| `StatusContainers` | `allbctl status containers` |
| `StatusSecurity` | `allbctl status security` |
| `StatusSystemctl` | `allbctl status systemctl` |
| `StatusGit` | `allbctl status git` |
| `StatusPorts` | `allbctl status ports` |
| `StatusCloudNative` | `allbctl status cloud-native` |
| `StatusCloudNativeAws` | `allbctl status cloud-native aws` |
| `Version` | `allbctl version` |
| `BootstrapStatus` | `allbctl bootstrap status` |

`Status` embeds the same objects the subcommands print: `data.ports` of a
`Status` document has the shape of `data` in a `StatusPorts` document, and
likewise for `runtimes`, `databases`, `network`, `packages`, `cloudNative`
and `projects`.

`data.system` of a `Status` document identifies the machine. `hardware` is
the one-line description the text output prints
(`"Apple MacBook Pro (Mac15,9)"`); `hardwareVendor`, `hardwareModel` and
`hardwareModelId` are its parts, each `null` when the machine does not say
(`hardwareModelId` only exists where the manufacturer's identifier differs
from the model name: Macs and Lenovo machines).

`status cloud-native gcp`, `azure` and `kubernetes` print a summary of the
local CLI configuration as text only. They have no document yet:
`--output json` is a usage error there.

## Conventions

- Names are lowerCamelCase and stable.
- Numbers are numbers. Sizes are integers in bytes and end in `Bytes`
  (`totalBytes`, `memoryBytes`); other units are in the name too
  (`clockGHz`, `signalDbm`, `speedMbps`).
- Every field is always present. What allbctl does not know is `null`; it is
  never omitted and never a placeholder string such as `"Unknown"`.
- A tool that is not installed is still listed, with `"installed": false`.
- An empty list is only a statement that there is nothing when the probe
  behind it completed. `StatusSecurity` says so per tool: `data.sshAgent`,
  `data.gpg` and `data.keyring` each have a `status` of `ok`,
  `notInstalled`, `notConfigured` (no SSH agent to ask, no GnuPG keyring),
  `timedOut`, `error`, or — keyring only — `unsupported`. After `timedOut`
  or `error` the keys are unknown, so `keys` is `[]` and `keyCount` is `0`
  without that meaning "none"; the text output prints a notice such as
  `gpg: timed out after 2s` in the same place.
- Arrays are never `null`; an empty list is `[]`.
- Ordering is deterministic.
- A few fields carry lines of another tool's output verbatim
  (`listing` in `StatusPackages`, `statusLines` in `StatusProjects`, `report`
  in `BootstrapStatus`). Their presence is part of the contract; their
  content is whatever that tool printed.

## Schemas

Each kind has a [JSON Schema](https://json-schema.org/) (draft 2020-12) that
describes every field. The binary carries them:

```bash
allbctl schema                  # list the kinds
allbctl schema StatusPorts      # one kind's schema
allbctl schema envelope         # the definitions every schema refers to
allbctl schema --all            # all of them as one self-contained bundle
```

The same files are published with this site under
[`/schemas/v1/`](https://aallbrig.github.io/allbctl/schemas/v1/bundle.schema.json): `<Kind>.schema.json`,
`envelope.schema.json` and `bundle.schema.json`. A kind's schema refers to
`envelope.schema.json` by a relative `$ref`; the bundle needs no other file.

Validating, with [check-jsonschema](https://check-jsonschema.readthedocs.io/):

```bash
allbctl schema --all > allbctl.schema.json
allbctl status --output json | check-jsonschema --schemafile allbctl.schema.json -
```

## Stability

- Within `apiVersion: allbctl/v1`, changes are **additive**: new fields, new
  kinds, new members of a list. A field is not renamed, removed or given
  another type.
- A breaking change gets a new `apiVersion`.
- The schemas set `additionalProperties: false`, so a document from a newer
  allbctl may not validate against an older schema. Validate against the
  schema of the version that produced the document — which is what
  `allbctl schema` prints — and write consumers that ignore fields they do
  not know.
- Closed sets are `enum`s in the schema (for example `protocol`: `tcp`,
  `udp`). Names of tools (`runtimes[].name`, `managers[].name`) are not
  closed: allbctl learns to detect more of them over time.

## Examples with jq

```bash
# TCP ports something is listening on
allbctl status ports -o json | jq '.data.listeners[] | select(.protocol == "tcp") | .port'

# Installed runtimes and their versions
allbctl status runtimes -o json | jq -r '.data.runtimes[] | select(.installed) | "\(.name) \(.version)"'

# Runtimes with a newer release available
allbctl status runtimes -o json | jq -r '.data.runtimes[] | select(.update != null) | "\(.name): \(.version) -> \(.update.version)"'

# Repositories with uncommitted or unpushed work
allbctl status projects --dirty -o json | jq -r '.data.repositories[].path'

# Package managers with updates waiting
allbctl status list-packages -o json | jq -r '.data.managers[] | select(.updatesAvailable > 0) | "\(.name): \(.updatesAvailable)"'

# Which machine is this?
allbctl status -o json | jq -r '.data.system | "\(.hardwareVendor) \(.hardwareModel)"'

# Disks more than 90% full, from the full report
allbctl status -o json | jq -r '.data.disks[] | select(.usedPercent > 90) | .mountpoint'

# Is the machine set up? What is missing?
allbctl bootstrap status -o json | jq -r '.data.sections[].notInPlace[] | "\(.step): \(.reason)"'

# Fail a script when git has no identity configured
allbctl status git -o json | jq -e '.data.userEmail != null' > /dev/null
```
