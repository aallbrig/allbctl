package cmd

import (
	"context"
	"fmt"
	"runtime"
	"strings"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// printNetworkInfo prints network information for status command
func printNetworkInfo(ctx context.Context) {
	// Use the enhanced network details function from network.go
	PrintNetworkInfo(ctx)
}

// routerIP looks up the default gateway with the operating system's tooling.
// It returns "Unknown" when the gateway cannot be determined.
//
// It is the context-aware replacement for getRouterIP (cmd/status.go), which
// stays until its caller in network.go has a context to pass.
func routerIP(ctx context.Context) string {
	var (
		argv  []string
		parse func(output string) (string, bool)
	)
	switch runtime.GOOS {
	case goosLinux:
		argv, parse = []string{"ip", "route"}, parseIPRouteGateway
	case goosDarwin:
		argv, parse = []string{"route", "-n", "get", "default"}, parseRouteGetGateway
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
// third word of the first line mentioning "default", as in
// "default via 192.0.2.1 dev eth0".
func parseIPRouteGateway(output string) (string, bool) {
	for line := range strings.SplitSeq(output, "\n") {
		if !strings.Contains(line, "default") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			return "", true
		}
		return fields[2], true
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
		parts := strings.Split(line, ":")
		if len(parts) < 2 {
			continue
		}
		if gateway := strings.TrimSpace(parts[1]); gateway != "" {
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

// printPortsSummary prints a summary of listening ports
func printPortsSummary() {
	info := gatherPortsInfo()
	fmt.Print(formatPortsSummary(info.TCPPorts, info.UDPPorts))
}
