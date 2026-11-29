---
weight: 1
title: "Bootstrap Status"
---

# Bootstrap Status

Check this machine against the bootstrap baseline. Nothing is changed.

## Usage

```bash
allbctl bootstrap status
allbctl bootstrap status --output json
```

`bootstrap status` is a **check**. It exits 0 only when everything is in
place. Otherwise it lists what is missing on stderr and exits 1, so it can
gate a script:

```bash
allbctl bootstrap status || allbctl bootstrap install
```

## What It Shows

### Expected Directories
Whether the required directories exist (`~/src`, and `~/bin` on macOS):
```
Expected Directories
-----
PRESENT /home/dev/src
```

A missing directory is shown as `NOT FOUND`.

### Required Tools
Whether `git` and `gh` are on `PATH`:
```
Required Tools
-----
INSTALLED git
NOT FOUND gh
```

### SSH Configuration
The SSH key and its GitHub registration:
```
SSH Configuration
-----
SSH KEY REGISTERED WITH GITHUB
```

Possible states:
- `SSH KEY REGISTERED WITH GITHUB` - the key exists and is registered
- `SSH KEY NOT REGISTERED WITH GITHUB` - the key exists but is not registered
- `SSH KEY NOT FOUND <path>` - there is no key at `~/.ssh/id_rsa.pub`
- `GITHUB CLI NOT FOUND (required for SSH key registration)` - `gh` is not installed
- `NOT AUTHENTICATED WITH GITHUB CLI` - run `gh auth login`
- `CANNOT LIST GITHUB SSH KEYS`, `CANNOT READ SSH KEY`, `INVALID SSH KEY FORMAT` -
  the check itself could not be made

### Expected Environment Variables (macOS)
```
Expected Environment Variables
-----
MISSING Envvar GITHUB_TOKEN
```

Only the presence of the variable is reported, never its value.

### Dotfiles
Whether the dotfiles repository is cloned:
```
Dotfiles
-----
CLONED /home/dev/src/dotfiles
```

Other states are `NOT CLONED <path>` and `EXISTS BUT NOT A GIT REPO <path>`.
A clone that needs attention gets a warning line with the command to run:

```
CLONED /home/dev/src/dotfiles
    ⚠ 2 uncommitted change(s) in dotfiles  (run: cd /home/dev/src/dotfiles && git status)
```

Warnings cover uncommitted changes, commits that are not pushed or not
pulled, an unreachable `origin`, and dotfile symlinks in the home directory
that are missing or point elsewhere. A warning does not make the check fail.

### Shell Config Tools
The tools referenced in the shell configuration files:
```
Shell Config Tools
-----
$HOME/.zshrc:
INSTALLED kubectl
MISSING   aws_completer
INSTALLED tmux
```

## Example Output

A machine that is not fully set up:

```
$ allbctl bootstrap status
Workstation Bootstrap Status:

  Expected Directories
  -----
  PRESENT /home/dev/src
  Required Tools
  -----
  INSTALLED git
  NOT FOUND gh
  SSH Configuration
  -----
  GITHUB CLI NOT FOUND (required for SSH key registration)
  Dotfiles
  -----
  CLONED /home/dev/src/dotfiles
  Shell Config Tools
  -----
  $HOME/.zshrc:
  INSTALLED kubectl
  INSTALLED tmux
  MISSING   aws_completer
Error: machine is not fully configured; not in place:
  - Installable Command: gh: command gh not found on PATH
  - SSH Key GitHub Registration: gh executable not found on PATH
  - Shell Config Tools: 1 tool(s) referenced in shell config are not available

$ echo $?
1
```

The report goes to stdout; the `Error:` summary goes to stderr.

## Color Coding

On a terminal:

- **Green** (`PRESENT`, `INSTALLED`, `CLONED`, `REGISTERED`) - in place
- **Red** (`NOT FOUND`, `MISSING`, `NOT CLONED`) - missing
- **Yellow** - a warning or a partial state

## JSON

`--output json` prints a `BootstrapStatus` document with one entry per
section and, in `notInPlace`, each step that is missing and why. The exit
code is the same as for the text output: the document is printed *and* the
command exits 1 when something is missing. See [JSON Output](../../json-output).

```bash
allbctl bootstrap status -o json | jq -r '.data.sections[].notInPlace[] | "\(.step): \(.reason)"'
```

## Next Steps

If status shows missing components:
```bash
# Apply what is missing
allbctl bootstrap install

# Or, with the SSH key as well
allbctl bootstrap install --register-ssh-keys
```
