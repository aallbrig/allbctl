---
title: "allbctl_status_network"
description: "auto-generated reference"
---

## allbctl status network

Display network interface information

### Synopsis

Display network interface information including IP addresses, router, connection type, VPN status, DNS, and connectivity.

This is the same output shown in the 'Network:' section of 'allbctl status'.

```
allbctl status network [flags]
```

### Options

```
  -h, --help   help for network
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
