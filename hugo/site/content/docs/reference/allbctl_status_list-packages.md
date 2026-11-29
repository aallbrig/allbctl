---
title: "allbctl_status_list-packages"
description: "auto-generated reference"
---

## allbctl status list-packages

Show package count summary from all detected package managers

### Synopsis

Show package count summary from all detected package managers.

By default, shows the same summary as the 'Packages:' section in 'allbctl status'.

For system package managers (apt, yum, brew, chocolatey, etc.), only explicitly
installed packages are counted, not their dependencies.

For programming runtime package managers (npm, pip, gem, etc.), only globally
installed packages are counted.

If a package manager is not detected on the system, it will not be displayed.

Use --detail flag to see the full list of all installed packages.

You can also specify a specific package manager to list only its packages:
  allbctl list-packages apt
  allbctl list-packages npm
  allbctl list-packages flatpak

```
allbctl status list-packages [package-manager] [flags]
```

### Options

```
  -d, --detail   Show detailed list of all packages instead of just counts
  -h, --help     help for list-packages
```

### Options inherited from parent commands

```
      --config string      config file (default is $HOME/.allbctl.yaml)
      --debug              Enable debug telemetry (structured logs, traces, and metrics to stderr)
  -o, --output text|json   Output format: text|json. json prints one JSON document (see 'allbctl schema') (default text)
```

### SEE ALSO

* [allbctl status](allbctl_status.md)	 - Display system information (like neofetch)
