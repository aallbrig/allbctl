---
weight: 10
title: "Systemctl"
---

# Status Systemctl

Display count of running systemd system and user services, including any failed services.

## Usage

```bash
allbctl status systemctl
allbctl status systemctl --output json
```

## Output

```
Systemd Services:

  System Services:
    Running: 87

  User Services:
    Running: 12
```

With failed services:
```
Systemd Services:

  System Services:
    Running: 37 (1 failed)

  User Services:
    Running: 25
```

Where there is no systemd, the command says so in one line and exits 0:

```
systemctl: not available on macOS
```

```
systemctl: not installed
```

The first is printed on macOS and Windows, the second on a Linux system
without `systemctl` (for example Alpine, or most containers).

## Information Displayed

| Field | Source |
|-------|--------|
| System Services Running | `systemctl list-units --type=service --state=running` |
| System Services Failed | `systemctl list-units --type=service --state=failed` |
| User Services Running | `systemctl --user list-units --type=service --state=running` |
| User Services Failed | `systemctl --user list-units --type=service --state=failed` |

## Notes

- Only available on Linux systems with systemd
- Failed services are shown in parentheses if count > 0
- Does not list individual service names — just counts

## Integration

Service counts are not part of the `allbctl status` report; run the
subcommand to see them.
