package cmd

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// defaultRoute is how both `ip route` and `route get` name the default route.
const defaultRoute = "default"

// renderNetworkSection gathers and renders the network information for the
// status command: the returning form of PrintNetworkInfo, telemetry included.
func renderNetworkSection(ctx context.Context) string {
	details := gatherNetworkDetails(ctx)
	recordNetworkTelemetry(ctx, details)
	return formatNetworkDetails(details)
}

// routerIP looks up the default gateway with the operating system's tooling.
// It returns "Unknown" when the gateway cannot be determined.
func routerIP(ctx context.Context) string {
	var (
		argv  []string
		parse func(output string) (string, bool)
	)
	switch runtime.GOOS {
	case goosLinux:
		argv, parse = []string{"ip", "route"}, parseIPRouteGateway
	case goosDarwin:
		argv, parse = []string{"route", "-n", "get", defaultRoute}, parseRouteGetGateway
	case goosWindows:
		argv, parse = []string{"ipconfig"}, parseIpconfigGateway
	default:
		return statusUnknown
	}

	out, err := proc.Output(ctx, argv[0], argv[1:]...)
	if err != nil {
		return statusUnknown
	}
	if gateway, ok := parse(string(out)); ok {
		return gateway
	}
	return statusUnknown
}

// parseIPRouteGateway reads the gateway from Linux `ip route` output: the
// word after "via" on the first default route that has one, as in
// "default via 192.0.2.1 dev eth0". A default route without "via" (a
// point-to-point link such as a VPN tunnel) has no gateway address.
func parseIPRouteGateway(output string) (string, bool) {
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != defaultRoute {
			continue
		}
		if i := slices.Index(fields, "via"); i >= 0 && i+1 < len(fields) {
			return fields[i+1], true
		}
	}
	return "", false
}

// parseRouteGetGateway reads the gateway from macOS `route -n get default`
// output, which has a line such as "    gateway: 192.0.2.1".
func parseRouteGetGateway(output string) (string, bool) {
	for line := range strings.SplitSeq(output, "\n") {
		if !strings.Contains(line, "gateway:") {
			continue
		}
		if fields := strings.Fields(line); len(fields) >= 2 {
			return fields[1], true
		}
	}
	return "", false
}

// parseIpconfigGateway reads the first non-empty "Default Gateway" value from
// Windows `ipconfig` output.
func parseIpconfigGateway(output string) (string, bool) {
	for line := range strings.SplitSeq(output, "\n") {
		if !strings.Contains(line, "Default Gateway") {
			continue
		}
		// Only the first colon separates the label from the value: an IPv6
		// gateway such as "fe80::1%12" contains more of them.
		_, value, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		if gateway := strings.TrimSpace(value); gateway != "" {
			return gateway, true
		}
	}
	return "", false
}

// formatPortsSummary renders the listening ports line, or "" when nothing is
// listening.
func formatPortsSummary(tcpPorts, udpPorts int) string {
	total := tcpPorts + udpPorts
	if total == 0 {
		return ""
	}
	return fmt.Sprintf("Ports:     %d listening (TCP: %d, UDP: %d)\n", total, tcpPorts, udpPorts)
}

// renderPortsSummary gathers and renders the summary of listening ports.
func renderPortsSummary(ctx context.Context) string {
	info := gatherListeningPorts(ctx)
	return formatPortsSummary(info.TCPPorts, info.UDPPorts)
}
