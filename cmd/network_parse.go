package cmd

import (
	"regexp"
	"strconv"
	"strings"
)

// Parsers for the output of the network tools `status network` shells out
// to. They are pure functions so they can be tested with captured output.

var (
	iwconfigSSIDPattern      = regexp.MustCompile(`ESSID:"([^"]+)"`)
	iwconfigFrequencyPattern = regexp.MustCompile(`Frequency:([0-9.]+)\s*GHz`)
	iwconfigSignalPattern    = regexp.MustCompile(`Signal level=(-?[0-9]+)\s*dBm`)
	iwLinkBitratePattern     = regexp.MustCompile(`tx bitrate:\s*([0-9.]+)\s*MBit/s`)
)

// vpnLinkMarkers are the substrings that mark a resolvectl line as
// belonging to a VPN link.
var vpnLinkMarkers = []string{"tun", "wg", "vpn"}

// parseDefaultRouteInterface returns the device of the first default route
// in `ip route` output, e.g. "default via 192.0.2.1 dev eth0 proto dhcp".
func parseDefaultRouteInterface(routes string) string {
	for line := range strings.SplitSeq(routes, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "default" {
			continue
		}
		for i, field := range fields[:len(fields)-1] {
			if field == "dev" {
				return fields[i+1]
			}
		}
	}
	return ""
}

// parseInterfaceRoute returns the destination of the first non-default
// route in `ip route` output that goes through ifaceName, e.g. "10.8.0.0/24"
// for "10.8.0.0/24 dev tun0 proto kernel scope link src 10.8.0.2".
func parseInterfaceRoute(routes, ifaceName string) string {
	if ifaceName == "" {
		return ""
	}
	for line := range strings.SplitSeq(routes, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] == "default" {
			continue
		}
		for i, field := range fields[:len(fields)-1] {
			if field == "dev" && fields[i+1] == ifaceName {
				return fields[0]
			}
		}
	}
	return ""
}

// parseIwconfig extracts the SSID, frequency and signal strength from
// `iwconfig <iface>` output and derives the signal quality and WiFi
// standard from them.
func parseIwconfig(output string) *WiFiInfo {
	info := &WiFiInfo{}

	if matches := iwconfigSSIDPattern.FindStringSubmatch(output); len(matches) > 1 {
		info.SSID = matches[1]
	}

	if matches := iwconfigFrequencyPattern.FindStringSubmatch(output); len(matches) > 1 {
		info.Frequency = matches[1] + " GHz"
		if ghz, err := strconv.ParseFloat(matches[1], 64); err == nil {
			info.Standard = wifiStandard(ghz)
		}
	}

	if matches := iwconfigSignalPattern.FindStringSubmatch(output); len(matches) > 1 {
		info.Signal = matches[1] + " dBm"
		if dBm, err := strconv.Atoi(matches[1]); err == nil {
			info.Quality = wifiSignalQuality(dBm)
		}
	}

	return info
}

// wifiSignalQuality grades a received signal strength in dBm.
func wifiSignalQuality(dBm int) string {
	switch {
	case dBm >= -50:
		return "Excellent"
	case dBm >= -60:
		return "Good"
	case dBm >= -70:
		return "Fair"
	default:
		return "Poor"
	}
}

// wifiStandard guesses the 802.11 generation from the band in GHz.
func wifiStandard(ghz float64) string {
	switch {
	case ghz >= 5.0:
		return "802.11ac/ax"
	case ghz >= 2.4:
		return "802.11n"
	default:
		return ""
	}
}

// parseIwLinkSpeed extracts the transmit bitrate from `iw dev <iface> link`
// output, e.g. "866.7 Mbps" for "tx bitrate: 866.7 MBit/s VHT-MCS 9".
func parseIwLinkSpeed(output string) string {
	speed := ""
	for line := range strings.SplitSeq(output, "\n") {
		if matches := iwLinkBitratePattern.FindStringSubmatch(line); len(matches) > 1 {
			speed = matches[1] + " Mbps"
		}
	}
	return speed
}

// parseResolvectlDNS reads `resolvectl status` output and splits the DNS
// servers into those of ordinary links and those of VPN links.
func parseResolvectlDNS(output string) (system, vpn []string) {
	inVPNSection := false

	for line := range strings.SplitSeq(output, "\n") {
		line = strings.TrimSpace(line)

		if containsAny(line, vpnLinkMarkers) {
			inVPNSection = true
		}
		// A new "Link N (name)" header for a non-VPN link ends the section.
		if strings.HasPrefix(line, "Link ") && !strings.Contains(line, "tun") && !strings.Contains(line, "wg") {
			inVPNSection = false
		}

		if !strings.HasPrefix(line, "DNS Servers:") && !strings.HasPrefix(line, "Current DNS Server:") {
			continue
		}
		_, value, _ := strings.Cut(line, ":")
		servers := strings.Fields(value)
		if inVPNSection {
			vpn = append(vpn, servers...)
		} else {
			system = append(system, servers...)
		}
	}
	return system, vpn
}

// parseResolvConf returns the nameserver entries of an /etc/resolv.conf.
func parseResolvConf(content string) []string {
	var servers []string
	for line := range strings.SplitSeq(content, "\n") {
		if !strings.HasPrefix(line, "nameserver") {
			continue
		}
		if fields := strings.Fields(line); len(fields) >= 2 {
			servers = append(servers, fields[1])
		}
	}
	return servers
}

// parseScutilDNS returns the resolvers listed by macOS `scutil --dns`,
// whose lines look like "  nameserver[0] : 192.0.2.53".
func parseScutilDNS(output string) []string {
	return valuesOfLinesContaining(output, "nameserver[")
}

// parseIpconfigDNS returns the resolvers listed by Windows `ipconfig /all`,
// whose lines look like "   DNS Servers . . . . . . . . . . . : 192.0.2.53".
func parseIpconfigDNS(output string) []string {
	return valuesOfLinesContaining(output, "DNS Servers")
}

// valuesOfLinesContaining returns, for each line containing marker, the
// text after the line's first colon. Only the first colon separates key
// from value, so IPv6 addresses survive intact.
func valuesOfLinesContaining(output, marker string) []string {
	var values []string
	for line := range strings.SplitSeq(output, "\n") {
		if !strings.Contains(line, marker) {
			continue
		}
		if _, value, found := strings.Cut(line, ":"); found {
			values = append(values, strings.TrimSpace(value))
		}
	}
	return values
}

// looksLikeIPv4 is a cheap sanity check on the public-IP service's reply.
func looksLikeIPv4(value string) bool {
	return value != "" && strings.Count(value, ".") == 3
}

func containsAny(s string, substrings []string) bool {
	for _, substring := range substrings {
		if strings.Contains(s, substring) {
			return true
		}
	}
	return false
}
