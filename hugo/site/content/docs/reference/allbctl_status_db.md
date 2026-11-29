---
title: "allbctl_status_db"
description: "auto-generated reference"
---

## allbctl status db

Display detected databases and their information

### Synopsis

Display detected database management systems (DBMS) and their information.

Shows database clients, versions, running status, and database files.

Examples:
  allbctl status db                  # Show all detected databases
  allbctl status db sqlite3          # Show only SQLite3 info
  allbctl status db postgres         # Show only PostgreSQL info
  allbctl status db --detail         # Show detailed info for all databases
  allbctl status db sqlite3 --detail # Show detailed SQLite3 info with .db files

```
allbctl status db [database] [flags]
```

### Options

```
  -d, --detail   Show detailed information including database files and environment variables
  -h, --help     help for db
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
