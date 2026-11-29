---
weight: 4
bookFlatSection: true
title: "Bootstrap Command"
---

# Bootstrap Command

The `allbctl bootstrap` command checks a workstation against a baseline and
brings it up to that baseline.

## Overview

Bootstrap provides three subcommands:

- [Status](status) - Check what is in place and what is missing. Changes nothing
- [Install](install) - Apply what is missing
- [Reset](reset) - Undo what can safely be undone

## The Baseline

### Directories
- `~/src` for source code
- `~/bin` (macOS only)

### Tools
- **git** - Version control system
- **gh** - GitHub CLI

### SSH Key (Optional)
- An SSH key at `~/.ssh/id_rsa.pub`, registered with GitHub
- `bootstrap status` always checks it; `bootstrap install` only generates and
  registers a key with the **`--register-ssh-keys`** flag

### Environment (macOS only)
- A `GITHUB_TOKEN` environment variable, which the GitHub CLI reads. It is
  checked, never set

### Dotfiles
- The dotfiles repository cloned to `~/src/dotfiles`
- Its `./fresh.sh` install script run

### Shell Tools
- The tools referenced in the shell configuration files (`.zshrc`, `.bashrc`,
  `.bash_profile`, `.profile`), reported as installed or missing. They are
  checked, never installed

## Quick Reference

```bash
# Check status (exits 1 while something is missing)
allbctl bootstrap status

# Apply the baseline (except the SSH key)
allbctl bootstrap install

# Apply the baseline, generating and registering an SSH key too
allbctl bootstrap install --register-ssh-keys

# Check first, install only when needed
allbctl bootstrap status || allbctl bootstrap install

# Undo what can safely be undone
allbctl bootstrap reset

# The check as a JSON document
allbctl bootstrap status --output json
```

## Exit Codes

| Command | `0` | `1` |
|---|---|---|
| `bootstrap status` | everything is in place | something is missing; it is listed on stderr |
| `bootstrap install` | every step succeeded | a step failed; the failed steps are listed on stderr |
| `bootstrap reset` | nothing failed (a non-empty directory that was left alone is not a failure) | a step failed |

## Platform Support

git and gh are installed with the platform's package manager:

- **Linux**: apt, dnf, yum, pacman, zypper, apk
- **macOS**: Homebrew
- **Windows**: winget, choco, scoop

## Aliases

- `allbctl bs` - Short for `allbctl bootstrap`
