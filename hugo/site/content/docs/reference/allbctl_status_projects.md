---
title: "allbctl_status_projects"
description: "auto-generated reference"
---

## allbctl status projects

Display git repositories in ~/src

### Synopsis

Display the git repositories found in the ~/src directory.

By default it lists every repository, most recently touched first, under the
'Projects:' totals line that 'allbctl status' also prints ('allbctl status'
itself only lists the five most recently touched). Use --limit to list fewer.
Dirty repos are marked with an asterisk (*).

Examples:
  allbctl status projects                        # List every repo
  allbctl status projects --limit 5              # The five most recently touched, as in 'allbctl status'
  allbctl status projects --all                  # List every repo with detailed totals
  allbctl status projects --dirty                # Show only dirty repos
  allbctl status projects --clean                # Show only clean repos
  allbctl status projects --dirty -v             # Show dirty repos with their changed files
  allbctl status projects --all --languages      # Show all repos with language breakdown
  allbctl status projects -v --languages=false   # Verbose without language breakdown
  allbctl status projects --dirty --limit 5      # Show at most five dirty repos

--all, --dirty and --clean select which repos are listed and cannot be combined.

```
allbctl status projects [flags]
```

### Options

```
      --all         List every repo, as the default does, with detailed totals (unpushed commits, changed files, CI)
      --clean       Show only clean repos
      --dirty       Show only dirty repos
  -h, --help        help for projects
      --languages   Show language breakdown for each repo (use --languages=false to hide) (default true)
      --limit int   Limit the number of projects shown (0 = no limit, show all)
  -v, --verbose     Show changed files (tracked and untracked) under each dirty repo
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
