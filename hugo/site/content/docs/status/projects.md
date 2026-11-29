---
weight: 2
title: "Projects"
---

# Status Projects

Display git repositories found in the `~/src` directory.

## Usage

```bash
# List every repository (default)
allbctl status projects

# Limit the number of repositories shown
allbctl status projects --limit 5

# List every repository with detailed totals
allbctl status projects --all

# Show only dirty repos
allbctl status projects --dirty

# Show only clean repos
allbctl status projects --clean
```

`--all`, `--dirty` and `--clean` cannot be combined, and `--limit` must not be
negative; either is a usage error (exit code 2).

## Flags

| Flag | Description |
|------|-------------|
| `--limit int` | Limit the number of projects shown (0 = no limit, show all) |
| `--all` | List every repo, as the default does, with detailed totals (unpushed commits, changed files, CI) |
| `--dirty` | Show only dirty repos |
| `--clean` | Show only clean repos |
| `-v, --verbose` | Show detailed information including changed files, CI status, and language breakdown |
| `--languages` | Show language breakdown for each repo (default `true`; use `--languages=false` to hide) |

## Output

### Default Mode
Shows all repositories sorted by most recently modified:

```
Projects: 12 total (7 dirty)
  Recently touched (12):
    ~/src/allbctl*   dev/allbctl        2026-03-07 16:19 EST -0500  [uncommitted changes]
    ~/src/dotfiles   dev/dotfiles       2026-03-07 11:40 EST -0500  ✓
    ~/src/notes*     dev/notes          2026-03-06 15:41 EST -0500  [unpushed commits]
    ~/src/scratch*   -                  2026-03-05 14:49 EST -0500  [uncommitted changes, no upstream]
    ~/src/website*   dev/website        2026-03-04 14:30 EST -0500  [ci failed]
    ~/src/tools      example/tools      2026-03-01 09:02 EST -0500
    ...
```

The columns are the path, the `owner/repo` of the `origin` remote (`-` when
there is none) and when the repository was last touched.

### Dirty repositories

A dirty repository is marked with an asterisk (`*`) and followed by the
reasons, in brackets:

| Label | Meaning |
|---|---|
| `uncommitted changes` | staged, unstaged or untracked files |
| `unpushed commits` | commits that are not on the upstream branch |
| `no upstream` | the current branch tracks no remote branch |
| `ci failed` | a CI check of the current branch failed |
| `ci pending` | a CI check of the current branch is still running |

A trailing `✓` means the CI checks of the current branch passed. CI status is
read with the GitHub CLI (`gh`); without it, or for a repository that is not
on GitHub, there is simply no CI information.

### Verbose Mode (`-v`)

Shows language breakdown, CI check details, and changed files for each repo:

```bash
allbctl status projects -v
```

```
Projects: 12 total (7 dirty, 20 files)

Recently touched (12):
  ~/src/allbctl*  dev/allbctl  2026-03-29 11:09 EDT -0400  [uncommitted changes]  ✓
      Languages: Go: 330.8 KB (74%) | Markdown: 83.7 KB (18%) | YAML: 8.4 KB (1%) | Shell: 7.8 KB (1%)
      ✓ test (ubuntu-latest)
      ✓ lint
      On branch main
      Changes not staged for commit:
      	modified:   cmd/projects.go
```

### Languages (`--languages`)

The `--languages` flag can be used standalone or combined with any filter flag
to show language breakdown without the full verbose output:

```bash
# Languages for all repos
allbctl status projects --all --languages

# Languages for dirty repos only
allbctl status projects --dirty --languages

# Verbose output WITHOUT languages
allbctl status projects -v --languages=false
```

Language detection analyzes tracked files in each repository (excluding vendored directories
like `vendor/` and `node_modules/`). Results are cached per commit SHA in
`~/.cache/allbctl/languages/` so repeated runs are fast.

### With `--limit N`
Shows at most N repositories:

```bash
allbctl status projects --limit 5
```

```
Projects: 12 total (7 dirty)
  Last 5 recently touched:
    ~/src/allbctl*   dev/allbctl        2026-03-07 16:19 EST -0500  [uncommitted changes]
    ~/src/dotfiles   dev/dotfiles       2026-03-07 11:40 EST -0500  ✓
    ~/src/notes*     dev/notes          2026-03-06 15:41 EST -0500  [unpushed commits]
    ~/src/scratch*   -                  2026-03-05 14:49 EST -0500  [uncommitted changes, no upstream]
    ~/src/website*   dev/website        2026-03-04 14:30 EST -0500  [ci failed]
```

### All (`--all`)

The same repositories as the default, under the same header followed by
detailed totals (a total that is zero is left out):

```
Projects: 12 total (7 dirty)  Total unpushed commits: 3  Total modified files: 14  Total untracked files: 6  Total CI failed: 1

  ~/src/allbctl*   dev/allbctl        2026-03-07 16:19 EST -0500  [uncommitted changes]
  ~/src/dotfiles   dev/dotfiles       2026-03-07 11:40 EST -0500  ✓
  ...
```

### Dirty only (`--dirty`)
```
Total dirty: 7  Total unpushed commits: 3  Total modified files: 14  Total untracked files: 6  Total CI failed: 1

  ~/src/allbctl*   dev/allbctl        2026-03-07 16:19 EST -0500  [uncommitted changes]
  ~/src/notes*     dev/notes          2026-03-06 15:41 EST -0500  [unpushed commits]
  ...
```

### Clean only (`--clean`)
```
Total clean: 5

  ~/src/dotfiles   dev/dotfiles       2026-03-07 11:40 EST -0500  ✓
  ~/src/tools      example/tools      2026-03-01 09:02 EST -0500
  ...
```

## Features

- Automatically finds all git repositories in ~/src
- Shows repository path, origin remote, and last modification time
- Marks dirty repositories with * and says why
- Sorts by modification time (most recent first)
- Supports filtering by dirty/clean status
- Verbose mode shows language breakdown, CI check status, and changed files
- Language detection results are cached per-commit for fast subsequent runs
- Cache stored in OS-appropriate location (`~/.cache/allbctl/` on Linux, `~/Library/Caches/allbctl/` on macOS, `%LOCALAPPDATA%\allbctl\` on Windows)

## Integration

The `allbctl status` command includes a projects section limited to 5 repos:

```
Projects: 12 total (7 dirty)
  Last 5 recently touched:
    ~/src/allbctl*  ...
    ...
```

To see all repositories without the limit, run `allbctl status projects` directly.
