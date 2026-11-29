---
weight: 6
title: "Git"
---

# Status Git

Display git global configuration including user name, email, and default editor.

## Usage

```bash
allbctl status git
allbctl status git --output json
```

## Output

```
Git Global Configuration:

  User Name:  Dev Eloper
  User Email: dev@example.test
  Editor:     vim
```

If git is not configured:
```
Git Global Configuration:

  User Name:  (not set)
  User Email: (not set)
  Editor:     (not set)
```

If git is not installed, the command says so in one line and exits 0:
```
git: not installed
```

## Configuration Shown

| Field | Source |
|-------|--------|
| User Name | `git config --global user.name` |
| User Email | `git config --global user.email` |
| Editor | `git config --global core.editor` |

## Notes

- Only reads global git configuration (`~/.gitconfig`), not per-repo settings
- Shows "(not set)" for unconfigured values
- Does not show credential helpers or other git settings

## Integration

Git configuration is not part of the `allbctl status` report; run the
subcommand to see it.
