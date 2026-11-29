---
weight: 7
title: "Network"
---

# Status Network

Display network interface information including IP addresses, gateway, DNS, VPN status, and internet connectivity.

## Usage

```bash
allbctl status network
allbctl status network --output json
```

## Output

### Wired Connection
```
Network:
  Primary Interface: eth0 (192.0.2.100/24)
    Gateway: 192.0.2.1

  DNS:
    System: 192.0.2.1

  Connectivity:
    Public IP: 203.0.113.10
    Internet: ✓ Connected

  Other Interfaces:
    lo: 127.0.0.1/8
    docker0: 172.17.0.1/16
```

### WiFi Connection
```
Network:
  Primary Interface: wlp0s20f3 (192.0.2.10/24)
    WiFi: example-wifi @ 5.24 GHz (802.11ac/ax)
    Speed: 866.7 Mbps | Signal: -56 dBm (Good)
    Gateway: 192.0.2.1

  DNS:
    System: 192.0.2.1

  Connectivity:
    Public IP: 203.0.113.10
    Internet: ✓ Connected

  Other Interfaces:
    lo: 127.0.0.1/8
    enp0s31f6: DOWN
    docker0: 172.17.0.1/16
```

### With a VPN
```
Network:
  Primary Interface: eth0 (192.0.2.100/24)
    Gateway: 192.0.2.1

  VPN Active: ✓ tun0 (10.8.0.2/24)
    Gateway: 10.8.0.0/24
    Status: Traffic routed via VPN

  DNS:
    System: 192.0.2.1
    VPN: 10.8.0.1

  Connectivity:
    Public IP: 198.51.100.20
    Internet: ✓ Connected
```

### No Internet
```
Network:
  Primary Interface: eth0 (192.0.2.100/24)
    Gateway: 192.0.2.1

  DNS:
    System: 192.0.2.1

  Connectivity:
    Internet: ✗ No connection
```

## Information Displayed

### Primary Interface
- Interface name and IP address with CIDR notation
- **WiFi** (Linux): SSID, frequency band, protocol (802.11ac/ax), link speed, signal strength in dBm with quality label (Excellent/Good/Fair/Poor)
- Default gateway, read from `ip route` (Linux), `route -n get default`
  (macOS) or the routing table (Windows). On Windows, when the routing table
  cannot be read, `ipconfig` is used instead; an adapter with both an IPv6 and
  an IPv4 gateway is reported with the IPv4 one

### DNS
- System DNS server(s): `resolvectl` or `/etc/resolv.conf` (Linux),
  `scutil --dns` (macOS), `ipconfig /all` (Windows)
- DNS servers of a VPN link, listed separately (Linux with `resolvectl`)

### Connectivity
- Public IPv4 address. It is the one thing here that has to be asked of
  someone else: allbctl sends a single `GET https://ifconfig.me/ip` itself
  (no `curl`; IPv4; `User-Agent: allbctl`; redirects are not followed; it
  gives up after 2 seconds). The answer is cached for 1 hour under a
  fingerprint of the local network (the default gateway and the address and
  state of every interface), so an unchanged network makes no request; a
  failed look-up is remembered for 5 minutes. Joining another network,
  a VPN coming up or going down, or `--refresh` asks again. The line is left
  out when the address is unknown, and offline nothing is asked at all.
- Internet connectivity status (✓ Connected / ✗ No connection): a TCP
  connection to a public DNS server (`8.8.8.8`, port 53) that is opened and
  closed again without sending anything

### Other Interfaces
- All non-primary interfaces with their IPs or DOWN status
- Includes loopback, Ethernet, Docker bridges, VPN tunnels, VirtualBox interfaces

## VPN Detection

allbctl recognises a VPN tunnel by the name of an interface that is up:
- `tun*`, `tap*` — OpenVPN and other generic tunnels
- `wg*` — WireGuard
- `ppp*` — PPP-based VPNs
- `vpn*` — generic

macOS `utun*` interfaces are not treated as VPNs: the system creates several
of them for its own services whether or not a VPN is connected.

## Integration

Network information is shown in the `allbctl status` output under the **Network:** section.
