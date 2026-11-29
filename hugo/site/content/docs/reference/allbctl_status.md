---
title: "allbctl_status"
description: "auto-generated reference"
---

## allbctl status

Display system information (like neofetch)

```
allbctl status [flags]
```

### Options

```
  -h, --help               help for status
  -o, --output text|json   Output format: text|json. json prints one JSON document (see 'allbctl schema') (default text)
      --refresh            Ignore every cached answer (tool versions, package counts, update checks, CI status, cloud connectivity) and ask again
```

### Options inherited from parent commands

```
      --config string   config file (default is $HOME/.allbctl.yaml)
      --debug           Enable debug telemetry (structured logs, traces, and metrics to stderr)
```

### SEE ALSO

* [allbctl](allbctl.md)	 - allbctl (aka allbrightctl) is a CLI for Andrew Allbright specific tasks
* [allbctl status cloud-native](allbctl_status_cloud-native.md)	 - Display cloud CLI information and resources
* [allbctl status containers](allbctl_status_containers.md)	 - Display container and virtualization information
* [allbctl status db](allbctl_status_db.md)	 - Display detected databases and their information
* [allbctl status git](allbctl_status_git.md)	 - Display git global configuration
* [allbctl status list-packages](allbctl_status_list-packages.md)	 - Show package count summary from all detected package managers
* [allbctl status network](allbctl_status_network.md)	 - Display network interface information
* [allbctl status ports](allbctl_status_ports.md)	 - Display listening ports
* [allbctl status projects](allbctl_status_projects.md)	 - Display git repositories in ~/src
* [allbctl status runtimes](allbctl_status_runtimes.md)	 - Display detected runtimes and their versions
* [allbctl status security](allbctl_status_security.md)	 - Display security and authentication status
* [allbctl status systemctl](allbctl_status_systemctl.md)	 - Display systemd service status
