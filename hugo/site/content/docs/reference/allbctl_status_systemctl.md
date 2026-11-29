---
title: "allbctl_status_systemctl"
description: "auto-generated reference"
---

## allbctl status systemctl

Display systemd service status

### Synopsis

Display count of running system and user services, and any failed services.

```
allbctl status systemctl [flags]
```

### Options

```
  -h, --help   help for systemctl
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
