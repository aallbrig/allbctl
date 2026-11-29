---
title: "allbctl_update"
description: "auto-generated reference"
---

## allbctl update

Update and upgrade all detected package managers

### Synopsis

Update and upgrade packages from all detected package managers on the system.

Runs update/upgrade commands for each detected package manager sequentially.
Some managers require sudo and will prompt for your password.

Supported managers: apt, flatpak, snap, dnf, yum, pacman, brew, choco, winget, npm, pipx, gem

Intentionally skipped:
  pip   - Risky to auto-upgrade all pip packages (can break system Python)
  cargo - No global upgrade mechanism
  go    - No global upgrade mechanism

Use --dry-run to preview what commands would be executed.
Use --managers to limit which package managers are updated.

A package manager that fails does not stop the others: every selected manager
is attempted, a summary of which succeeded, failed and were skipped is
printed, and the exit code is 1 when any of them failed.

--managers accepts only the supported managers listed above; any other name
is a usage error (exit code 2). A supported manager that is not installed on
this system is skipped, which is not a failure. --dry-run executes nothing
and so never fails because an update would.

Ctrl-C interrupts the package manager that is running, skips the ones still
queued and exits with code 130.

Examples:
  allbctl update                    # Update everything detected
  allbctl update --dry-run          # Preview what would happen
  allbctl update --managers apt,npm # Only update apt and npm

```
allbctl update [flags]
```

### Options

```
      --dry-run            Preview update commands without executing them
  -h, --help               help for update
      --managers strings   Comma-separated list of package managers to update (default: all detected)
```

### Options inherited from parent commands

```
      --config string   config file (default is $HOME/.allbctl.yaml)
      --debug           Enable debug telemetry (structured logs, traces, and metrics to stderr)
```

### SEE ALSO

* [allbctl](allbctl.md)	 - allbctl (aka allbrightctl) is a CLI for Andrew Allbright specific tasks
