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
	switch runtime.GOOS {
	case goosLinux:
		return firstGateway(commandGateway(ctx, parseIPRouteGateway, "ip", "route"))
	case goosDarwin:
		return firstGateway(commandGateway(ctx, parseRouteGetGateway, "route", "-n", "get", defaultRoute))
	case goosWindows:
		// ipconfig labels its fields in the display language, so it is
		// only asked when the routing table cannot be read.
		return firstGateway(
			func() (string, bool) { return netRouteGateway(ctx) },
			commandGateway(ctx, parseIpconfigGateway, "ipconfig"),
		)
	default:
		return statusUnknown
	}
}

// firstGateway asks each source in turn and returns the first gateway found,
// or "Unknown" when none has one.
func firstGateway(sources ...func() (string, bool)) string {
	for _, source := range sources {
		if gateway, ok := source(); ok {
			return gateway
		}
	}
	return statusUnknown
}

// commandGateway builds a gateway source that runs a command and parses
// its output.
func commandGateway(ctx context.Context, parse func(output string) (string, bool), name string, args ...string) func() (string, bool) {
	return func() (string, bool) {
		out, err := proc.Output(ctx, name, args...)
		if err != nil {
			return "", false
		}
		return parse(string(out))
	}
}

// netRouteScript prints the Windows default routes as JSON. Its property
// names are the same in every display language. A missing address family
// is not an error: the other one may still have a default route.
const netRouteScript = "Get-NetRoute -DestinationPrefix '0.0.0.0/0','::/0' -ErrorAction SilentlyContinue | " +
	"Select-Object -Property DestinationPrefix,NextHop,RouteMetric,InterfaceMetric | ConvertTo-Json -Compress"

// netRoute is one default route as Get-NetRoute reports it.
type netRoute struct {
	DestinationPrefix string
	NextHop           string
	RouteMetric       int
	InterfaceMetric   int
}

// netRouteGateway reads the default gateway from the Windows routing table
// through PowerShell.
func netRouteGateway(ctx context.Context) (string, bool) {
	out, ok := powershellOutput(ctx, netRouteScript)
	if !ok {
		return "", false
	}
	return parseNetRouteGateway(out)
}

// parseNetRouteGateway picks the gateway out of netRouteScript's output:
// the next hop of the default route Windows itself would use, which is the
// one with the lowest route metric plus interface metric, IPv4 before IPv6.
// On-link routes (next hop 0.0.0.0 or ::, as on a VPN tunnel) have no
// gateway and are skipped.
func parseNetRouteGateway(output string) (string, bool) {
	routes, err := decodePowerShellJSON[netRoute](output)
	if err != nil {
		return "", false
	}

	var best *netRoute
	for i := range routes {
		route := &routes[i]
		if route.NextHop == "" || route.NextHop == "0.0.0.0" || route.NextHop == "::" {
			continue
		}
		if best == nil || isPreferredRoute(route, best) {
			best = route
		}
	}
	if best == nil {
		return "", false
	}
	return best.NextHop, true
}

// isPreferredRoute reports whether Windows would use candidate rather than
// current: an IPv4 route before an IPv6 one, then the lower total metric.
func isPreferredRoute(candidate, current *netRoute) bool {
	candidateIPv6, currentIPv6 := strings.Contains(candidate.NextHop, ":"), strings.Contains(current.NextHop, ":")
	if candidateIPv6 != currentIPv6 {
		return !candidateIPv6
	}
	return candidate.RouteMetric+candidate.InterfaceMetric < current.RouteMetric+current.InterfaceMetric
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
// Windows `ipconfig` output. The label is only matched in English; see
// netRouteGateway for the source that works in every display language.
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
