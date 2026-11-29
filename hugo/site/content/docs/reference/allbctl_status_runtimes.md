---
title: "allbctl_status_runtimes"
description: "auto-generated reference"
---

## allbctl status runtimes

Display detected runtimes and their versions

### Synopsis

Display detected programming language runtimes and their versions.

This is the same output shown in the 'Runtimes:' section of 'allbctl status'.

```
allbctl status runtimes [flags]
```

### Options

```
  -h, --help   help for runtimes
```

### Options inherited from parent commands

```
      --config string      config file (default is $HOME/.allbctl.yaml)
      --debug              Enable debug telemetry (structured logs, traces, and metrics to stderr)
  -o, --output text|json   Output format: text|json. json prints one JSON document (see 'allbctl schema') (default text)
      --refresh            Ignore every cached answer (tool versions, package counts, update checks, CI status, cloud connectivity) and ask again
```

### SEE ALSO

* [allbctl status](allbctl_status.md)	 - Display system information (like neofetch)
