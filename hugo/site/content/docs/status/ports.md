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

On Linux, each detail line is the protocol, the port and the owning process
with its PID (processes of other users are only visible to root):

```
Listening Ports:

  TCP Ports: 3
  UDP Ports: 2
  Total:     5

  Details:
    udp:53 (systemd-resolve, pid 612)
    udp:68
    tcp:22 (sshd, pid 801) [2 sockets]
    tcp:5432
```

A service that listens on both IPv4 and IPv6 has one socket for each. Both
are counted, and `--output json` lists both; the text view shows sockets
that read the same on one line, marked with how many it stands for.

On macOS the lines carry the bound address:

```
  Details:
    tcp:*:49152 (rapportd, pid 501)
    tcp:*:7000 (ControlCenter, pid 750) [2 sockets]
    tcp:[::1]:3000 (node, pid 1234)
    udp:*:5353 (mDNSResponder, pid 300)
```

On Windows `netstat` only reports the PID: `TCP:0.0.0.0:135 (pid 1000)`.

## Information Displayed

- **TCP Ports** — count of listening TCP sockets
- **UDP Ports** — count of bound UDP sockets
- **Total** — combined count
- **Details** — one line per distinct socket description

For the address, port, process name and PID as separate fields, use
`--output json` (see [JSON Output](../../json-output)).

## Detection

| Platform | Tool |
|---|---|
| Linux | `ss -tulpn`, or `netstat -tulpn` when `ss` is not installed |
| macOS | `lsof +c 0 -iTCP -sTCP:LISTEN -P -n` and `lsof +c 0 -iUDP -P -n`; `ps` names a process whose executable file is only a version number |
| Windows | `netstat -ano` |

Only **listening** sockets are shown, not established connections.

## Integration

Port count is shown inline in `allbctl status`:

```
Ports:     24 listening (TCP: 18, UDP: 6)
```

Run `allbctl status ports` to see the full port list with details.
