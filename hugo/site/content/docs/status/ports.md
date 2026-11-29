---
weight: 8
title: "Ports"
---

# Status Ports

Display count of listening TCP/UDP ports and details about what is listening.

## Usage

```bash
allbctl status ports
allbctl status ports --output json
```

## Output

On Linux, each detail line is the protocol, the port and what `ss` reports
about the owning process (processes of other users are only visible to root):

```
Listening Ports:

  TCP Ports: 3
  UDP Ports: 2
  Total:     5

  Details:
    udp:53 (users:(("systemd-resolve",pid=612,fd=13)))
    udp:68
    tcp:22 (users:(("sshd",pid=801,fd=3)))
    tcp:22 (users:(("sshd",pid=801,fd=4)))
    tcp:5432
```

A service that listens on both IPv4 and IPv6 has one socket for each and is
listed, and counted, twice.

On macOS the lines carry the bound address and the command name:

```
  Details:
    tcp:*:49152 (rapportd)
    tcp:[::1]:3000 (node)
    udp:*:5353 (mDNSRespo)
```

## Information Displayed

- **TCP Ports** — count of listening TCP sockets
- **UDP Ports** — count of bound UDP sockets
- **Total** — combined count
- **Details** — one line per socket

For the address, port, process name and PID as separate fields, use
`--output json` (see [JSON Output](../../json-output)).

## Detection

| Platform | Tool |
|---|---|
| Linux | `ss -tulpn`, or `netstat -tulpn` when `ss` is not installed |
| macOS | `lsof -iTCP -sTCP:LISTEN -P -n` and `lsof -iUDP -P -n` |
| Windows | `netstat -ano` |

Only **listening** sockets are shown, not established connections.

## Integration

Port count is shown inline in `allbctl status`:

```
Ports:     24 listening (TCP: 18, UDP: 6)
```

Run `allbctl status ports` to see the full port list with details.
