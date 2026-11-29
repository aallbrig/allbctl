---
title: "allbctl_status_list-packages"
description: "auto-generated reference"
---

## allbctl status list-packages

Show package count summary from all detected package managers

### Synopsis

Show package count summary from all detected package managers.

By default, shows one line per package manager with the number of packages it
has installed: the counts of the 'Packages:' section in 'allbctl status',
without the "(N want updates)" hints. Checking for updates asks every package
manager (some of them over the network), so this command leaves it out; use
'allbctl status' or '--output json' (the updatesAvailable field) to see them.

For system package managers (apt, yum, brew, chocolatey, etc.), only explicitly
installed packages are counted, not their dependencies.

For programming runtime package managers (npm, pip, gem, etc.), only globally
installed packages are counted.

If a package manager is not detected on the system, it will not be displayed.

Use --detail flag to see the full list of all installed packages.

You can also specify a specific package manager to list only its packages:
  allbctl status list-packages apt
  allbctl status list-packages npm
  allbctl status list-packages flatpak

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
      --refresh            Ignore every cached answer (tool versions, package counts, update checks, CI status, cloud connectivity) and ask again
```

### SEE ALSO

* [allbctl status](allbctl_status.md)	 - Display system information (like neofetch)
