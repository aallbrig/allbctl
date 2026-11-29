---
weight: 3
title: "Bootstrap Reset"
---

# Bootstrap Reset

Undo what `bootstrap install` set up, as far as that can be done safely.

## Usage

```bash
allbctl bootstrap reset
```

There is no confirmation prompt and no dry run.

## What It Does

For each part of the baseline:

| Part | What reset does |
|---|---|
| Expected directories (`~/src`, `~/bin` on macOS) | Removes the directory **only if it is empty** |
| Required tools (`git`, `gh`) | Nothing: `❌ Cannot auto-uninstall git - please uninstall manually` |
| SSH key registration | Nothing: `❌ Cannot auto-uninstall SSH key registration - please remove manually from GitHub` |
| `GITHUB_TOKEN` (macOS) | Nothing: the variable is yours to unset |
| Dotfiles | Nothing: `❌ Cannot auto-uninstall dotfiles from <path> - please remove manually` |
| Shell config tools | Nothing: `Shell config tools checker does not support uninstall` |

### Directories with contents are never deleted

A directory that still has anything in it, such as a `~/src` full of
repositories, is left exactly as it is and reported:

```
Expected Directory /home/dev/src: left untouched (not empty)
```

That is the safety working, not a failure, so it does not affect the exit
code.

## Output and Exit Code

The command first prints a short `System Info` block, then one block per part
of the baseline with what was (or was not) undone, then the
`left untouched` notices.

- Exit code 0: nothing failed. Directories that were left untouched and the
  parts that are yours to remove by hand do not count as failures.
- Exit code 1: a step that should have been undone could not be; the failed
  steps are listed on stderr.

## Manual Cleanup

### Remove Dotfiles
```bash
rm -rf ~/src/dotfiles
```

### Remove SSH Keys
1. Remove from GitHub:
   - Visit https://github.com/settings/keys
   - Delete the key for this machine

2. Remove local key:
   ```bash
   rm ~/.ssh/id_rsa ~/.ssh/id_rsa.pub
   ```

### Remove Tools

**Linux (apt)**:
```bash
sudo apt remove gh git
```

**Linux (dnf)**:
```bash
sudo dnf remove gh git
```

**macOS (brew)**:
```bash
brew uninstall gh git
```

**Windows (winget)**:
```powershell
winget uninstall GitHub.cli
winget uninstall Git.Git
```

### Remove Directories
```bash
# Only when you are sure nothing in it is needed
rm -rf ~/src
```

## Why So Little Is Removed

1. **Data safety** - `~/src` holds your code
2. **SSH keys** - removing one from GitHub changes your account
3. **System tools** - git and gh are used by other software
4. **Dotfiles** - they may contain changes you have not pushed

## Testing Workflow

Reset is mostly useful when testing bootstrap in a throwaway VM or container:

```bash
allbctl bootstrap install
allbctl bootstrap status
allbctl bootstrap reset
# ... remove the rest by hand
allbctl bootstrap status
```

## Related Commands

- [Bootstrap Status](status) - Check current state
- [Bootstrap Install](install) - Apply the baseline
