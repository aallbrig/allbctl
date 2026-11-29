---
title: "allbctl_bootstrap_status"
description: "auto-generated reference"
---

## allbctl bootstrap status

Check workstation bootstrap status

### Synopsis

Check the status of workstation bootstrap configuration including directories, tools, SSH keys, and dotfiles.

This is a check: it exits 0 only when the machine is fully configured, and
1 (listing what is missing on stderr) when it is not.

```
allbctl bootstrap status [flags]
```

### Options

```
  -h, --help               help for status
  -o, --output text|json   Output format: text|json. json prints one JSON document (see 'allbctl schema') (default text)
```

### Options inherited from parent commands

```
      --config string   config file (default is $HOME/.allbctl.yaml)
      --debug           Enable debug telemetry (structured logs, traces, and metrics to stderr)
```

### SEE ALSO

* [allbctl bootstrap](allbctl_bootstrap.md)	 - Manage workstation bootstrap configuration
