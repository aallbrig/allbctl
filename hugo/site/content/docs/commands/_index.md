---
weight: 2
bookFlatSection: true
title: "Commands"
---

# Commands Overview

allbctl is organized into a few main commands and their subcommands. The
[Reference](../reference) section has the generated help of every one.

## Main Commands

- **`allbctl status`** - Display system information (see [Status Command](../status))
- **`allbctl bootstrap`** - Check or apply the workstation baseline (see [Bootstrap Command](../bootstrap)); alias `bs`
- **`allbctl update`** - Update and upgrade every detected package manager; aliases `up`, `upgrade`
- **`allbctl schema`** - Print the JSON Schema of the `--output json` documents (see [JSON Output](../json-output))
- **`allbctl version`** - Show version and commit
- **`allbctl completion`** - Generate shell completion scripts (bash, zsh, fish, PowerShell)

## Status Subcommands

- **`allbctl status runtimes`** - Show detected programming runtimes
- **`allbctl status projects`** - Show git repositories in ~/src
- **`allbctl status list-packages`** - Show package counts
- **`allbctl status db`** - Show detected databases
- **`allbctl status cloud-native`** - Show cloud CLI tools (AWS, GCP, Azure, kubectl); alias `cn`
- **`allbctl status containers`** - Show container runtimes and virtualization
- **`allbctl status git`** - Show git global configuration
- **`allbctl status network`** - Show network interfaces and connectivity
- **`allbctl status ports`** - Show listening TCP/UDP ports
- **`allbctl status security`** - Show SSH keys, GPG keys, and keyring
- **`allbctl status systemctl`** - Show systemd service counts

## Bootstrap Subcommands

- **`allbctl bootstrap status`** - Check the baseline; exits 1 while something is missing
- **`allbctl bootstrap install`** - Apply what is missing
- **`allbctl bootstrap reset`** - Undo what can safely be undone

## Flags

Global, on every command:

- `--config string` - Config file path (default: `$HOME/.allbctl.yaml`)
- `--debug` - Print structured logs, traces and metrics to stderr
- `--help, -h` - Show help

On `status` and all of its subcommands, `version` and `bootstrap status`:

- `--output, -o text|json` - Output format; `json` prints one JSON document (see [JSON Output](../json-output))

## Exit Codes

| Code | Meaning |
|---|---|
| `0` | Success. |
| `1` | The command ran and failed, or a check did not pass: a package manager failed to update, a bootstrap step failed, `bootstrap status` found the machine not fully configured, or the database, package manager or AWS profile asked for by name is not on this machine. |
| `2` | Usage error: unknown command, flag or argument, or an invalid flag value. Nothing was attempted. |
| `130` | Interrupted by SIGINT (Ctrl-C) or SIGTERM. |

Command output is written to stdout. Errors and diagnostics are written to
stderr, and an error is reported exactly once.

A status subcommand asked about a tool that is not there answers in one line
and exits 0, because that is the status that was asked for:

```
$ allbctl status git
git: not installed

$ allbctl status systemctl
systemctl: not available on macOS
```

## Quick Reference

```bash
# System info
allbctl status

# Check the workstation baseline, apply it when something is missing
allbctl bootstrap status || allbctl bootstrap install

# Show runtimes
allbctl status runtimes

# Show projects (all repos, most recent first)
allbctl status projects

# Show packages
allbctl status list-packages

# Show databases
allbctl status db
allbctl status db sqlite3 --detail

# Show network
allbctl status network

# Show containers
allbctl status containers

# Show listening ports
allbctl status ports

# Preview a package manager update
allbctl update --dry-run

# Machine-readable output
allbctl status ports --output json

# Show version
allbctl version
```
