---
title: "allbctl_bootstrap_install"
description: "auto-generated reference"
---

## allbctl bootstrap install

Install and configure workstation bootstrap

### Synopsis

Install and configure workstation bootstrap including directories, tools, SSH keys, and dotfiles.

By default, SSH key generation and GitHub registration are SKIPPED.
Use --register-ssh-keys flag to enable SSH key generation and GitHub registration.

Every step is attempted even when an earlier one fails. Exits 1, listing the
failed steps on stderr, when any step failed.

A step allbctl cannot carry out itself is listed under "Manual steps
required" with what to do, and does not affect the exit code: a tool named
in a shell start-up file (allbctl does not know which package provides it),
or a system package on Linux that needs root when allbctl is not root and
sudo would ask for a password. allbctl never prompts for a password: it uses
"sudo -n" when that works and otherwise prints the command to run.

```
allbctl bootstrap install [flags]
```

### Options

```
  -h, --help                help for install
      --register-ssh-keys   Generate SSH keys and register with GitHub (requires gh CLI)
```

### Options inherited from parent commands

```
      --config string   config file (default is $HOME/.allbctl.yaml)
      --debug           Enable debug telemetry (structured logs, traces, and metrics to stderr)
```

### SEE ALSO

* [allbctl bootstrap](allbctl_bootstrap.md)	 - Manage workstation bootstrap configuration
