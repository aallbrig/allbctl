---
title: "allbctl_schema"
description: "auto-generated reference"
---

## allbctl schema

Print the JSON Schema of allbctl's JSON output

### Synopsis

Print the JSON Schema (draft 2020-12) of the documents printed by --output json.

Every document has the same envelope:

  {
    "apiVersion": "allbctl/v1",
    "kind": "<Kind>",
    "generatedAt": "<RFC 3339 timestamp, UTC>",
    "allbctlVersion": "<version>",
    "host": {"os": "...", "arch": "..."},
    "data": { ... }
  }

and "kind" says which command produced it and what "data" holds. Without an
argument, the kinds are listed one per line. With a kind (its case does not
matter), that kind's schema is printed. A kind's schema refers to the
envelope fields by $ref; "allbctl schema envelope" prints those shared
definitions. With --all, every schema is printed as one self-contained
bundle that validates a document of any kind without fetching anything.

Changes within apiVersion allbctl/v1 are additive; a breaking change gets a
new apiVersion. The schemas forbid unknown properties, so validate against
the schema of the allbctl version that produced the document, which is what
this command prints.

The same files are published at https://aallbrig.github.io/allbctl/schemas/v1/

Examples:
  allbctl schema                         # List the kinds
  allbctl schema StatusPorts             # Schema of 'allbctl status ports --output json'
  allbctl schema envelope                # The definitions every schema shares
  allbctl schema --all > bundle.json     # Every schema in one file
  allbctl status ports --output json | jq '.data.listeners[] | select(.protocol == "tcp") | .port'

```
allbctl schema [kind] [flags]
```

### Options

```
      --all    Print every schema as one bundle
  -h, --help   help for schema
```

### Options inherited from parent commands

```
      --config string   config file (default is $HOME/.allbctl.yaml)
      --debug           Enable debug telemetry (structured logs, traces, and metrics to stderr)
```

### SEE ALSO

* [allbctl](allbctl.md)	 - allbctl (aka allbrightctl) is a CLI for Andrew Allbright specific tasks
