---
weight: 2
title: "Bootstrap Install"
---

# Bootstrap Install

Apply the bootstrap baseline to this machine.

## Usage

```bash
# Everything except the SSH key
allbctl bootstrap install

# With SSH key generation and GitHub registration
allbctl bootstrap install --register-ssh-keys
```

Every step is attempted even when an earlier one fails. The command exits 0
when no step failed, and otherwise lists the failed steps on stderr and
exits 1.

A step allbctl cannot carry out itself is not a failure. It is listed at the
end under `Manual steps required:` with what to do, and does not affect the
exit code:

```
Manual steps required:
  - Installable Command: gh: run: sudo apt install -y gh
  - Shell Config Tools: install direnv, fzf with your package manager
```

## What Gets Applied

### 1. Directories
Creates `~/src` (and `~/bin` on macOS) when missing.

### 2. Tools
Installs **git** and **gh** (the GitHub CLI) when they are not on `PATH`,
with the first package manager found:

- Linux: apt, dnf, yum, pacman, zypper or apk
- macOS: Homebrew (which must already be installed)
- Windows: winget, then choco, then scoop

The package manager is run non-interactively (for example
`apt install -y gh`). On Linux it needs root privileges:

- as root, it is run directly;
- otherwise it is run through `sudo -n` when sudo would not ask for a
  password (passwordless sudo, or a cached credential from a recent `sudo`);
- otherwise nothing is attempted and the command to run is listed as a
  manual step, for example `Installable Command: gh: run: sudo apt install -y gh`.

allbctl never prompts for a password. To let it install the tools, run
`sudo -v` first, or run the listed commands yourself.

`gh` is not in the default repositories of every distribution; where the
package is unknown, the step fails and names the command it tried.

### 3. SSH Key (only with `--register-ssh-keys`)
- Generates a key pair at `~/.ssh/id_rsa` if there is none
- Registers the public key with GitHub through the GitHub CLI

### 4. Dotfiles
- Clones `https://github.com/aallbrig/dotfiles` to `~/src/dotfiles`
- Runs its `./fresh.sh` install script

### 5. Checks that are not applied
- **Shell config tools**: tools referenced in the shell configuration files
  but not installed are listed for you to install, as a manual step: allbctl
  does not know which package provides them. `bootstrap status` keeps
  reporting them as missing (and exits 1) until they are installed.
- **`GITHUB_TOKEN`** (macOS): reported, never set.

## Flags

### --register-ssh-keys
```bash
gh auth login
allbctl bootstrap install --register-ssh-keys
```

Enables SSH key generation and GitHub registration. Without the flag, the
whole SSH step is skipped.

**Requirements**:
- GitHub CLI (`gh`) must be installed
- You must be authenticated: `gh auth login`

**Why it is optional**:
- Not everyone uses SSH for git
- It is unwanted in CI and test environments
- It changes your GitHub account

## Idempotency

`bootstrap install` is safe to run again: a step that is already in place is
reported and skipped.

```
PRESENT /home/dev/src
✅ Directory already exists
```
```
INSTALLED git
✅ Already installed git
```
```
CLONED /home/dev/src/dotfiles
✅ Dotfiles already cloned, skipping clone
```

## Example

```bash
# Check what is missing
allbctl bootstrap status

# Apply it
allbctl bootstrap install

# Verify
allbctl bootstrap status
```

The output has one block per group of the baseline, `Applying configuration:
<group>`, with the state of each step and what was done about it. The exact
lines depend on the machine; the messages you will see include:

| Message | Meaning |
|---|---|
| `✅ Created directory <path>` | a directory was created |
| `Installing gh...` / `Using: <command>` | a tool is being installed, and with which command |
| `✅ Successfully installed gh` | the tool was installed |
| `❌ Failed to install gh` | the package manager failed |
| `⚠️  Needs root privileges; nothing was installed. ...` | Linux, not root, and sudo would prompt: a manual step |
| `⚠️  Homebrew not found; nothing was installed. ...` | macOS without Homebrew: a manual step |
| `⚠️  No supported package manager found for <OS>; nothing was installed. ...` | none of the package managers allbctl drives is on PATH: a manual step |
| `⚠️  No package configured for gh; nothing was installed. ...` | allbctl does not know the tool's package for the package manager present: a manual step |
| `Cloning <url> to <path>...` / `✅ Dotfiles cloned successfully` | the dotfiles were cloned |
| `Running install script: ./fresh.sh` / `✅ Install script completed` | the dotfiles script ran |
| `Generating SSH key...` / `✅ SSH key generated` | with `--register-ssh-keys` |
| `Registering SSH key with GitHub...` / `✅ SSH key registered with GitHub` | with `--register-ssh-keys` |

When a step fails, the command ends with a summary on stderr:

```
Error: bootstrap install failed for:
  - Installable Command: gh: exit status 100
```

## Platform-Specific Notes

### Linux
- The package manager is detected automatically
- Package installation needs root privileges: allbctl uses `sudo -n` when
  that works without a password and otherwise lists the command to run

### macOS
- Tools are installed with Homebrew. Without it nothing is attempted and
  each tool is listed as a manual step:
  `install Homebrew (https://brew.sh/), then run: brew install gh`

### Windows
- Tries winget, then choco, then scoop
- The dotfiles install script is a shell script: it needs Git Bash or WSL

## Troubleshooting

### A tool fails to install
```
❌ Failed to install gh
```

- Check that the package manager works on its own
- Install manually: https://cli.github.com/manual/installation
- `⚠️  No supported package manager found for Linux` is not a failure but
  a manual step: none of apt, dnf, yum, pacman, zypper or apk is present,
  so allbctl attempted nothing

### The dotfiles script fails
```
❌ Install script failed
```

- Run it by hand to see why: `cd ~/src/dotfiles && ./fresh.sh`
- `⚠️  Install script not found: <path>` means the repository has no `fresh.sh`

### SSH key registration fails
```
⚠️  Please authenticate with GitHub CLI first:
   gh auth login
```

- Authenticate, then run the command again
- Check network connectivity and access to your GitHub account

## Configuration

The dotfiles repository (`https://github.com/aallbrig/dotfiles`), its
location (`~/src/dotfiles`) and its install script (`./fresh.sh`) are fixed in
`pkg/computersetup/providers/common.go`; there is no flag or configuration
file for them.

## Next Steps

```bash
# Verify the baseline
allbctl bootstrap status

# Look at the machine
allbctl status
```
