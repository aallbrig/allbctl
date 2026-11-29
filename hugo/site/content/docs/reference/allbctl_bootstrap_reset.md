---
title: "allbctl_bootstrap_reset"
description: "auto-generated reference"
---

## allbctl bootstrap reset

Reset workstation bootstrap configuration

### Synopsis

Reset workstation bootstrap configuration, removing directories, tools, SSH keys, and dotfiles.

A directory that still has contents is never deleted: it is reported as
"left untouched (not empty)". That is the safety working, not a failure, so
it does not affect the exit code. Exits 1, listing the failed steps on
stderr, when any other step failed.

```
allbctl bootstrap reset [flags]
```

### Options

```
  -h, --help   help for reset
```

### Options inherited from parent commands

```
      --config string   config file (default is $HOME/.allbctl.yaml)
      --debug           Enable debug telemetry (structured logs, traces, and metrics to stderr)
```

### SEE ALSO

* [allbctl bootstrap](allbctl_bootstrap.md)	 - Manage workstation bootstrap configuration
