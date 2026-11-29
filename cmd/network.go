package cmd

import (
	"context"
	"fmt"
	"net"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	psnet "github.com/shirou/gopsutil/v4/net"
	"github.com/spf13/cobra"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/aallbrig/allbctl/pkg/output"
	"github.com/aallbrig/allbctl/pkg/outputschema"
	"github.com/aallbrig/allbctl/pkg/proc"
	"github.com/aallbrig/allbctl/pkg/telemetry"
)

// Interface states shown in the network section.
const (
	ifaceStatusUp   = "UP"
	ifaceStatusDown = "DOWN"
)

// connectivityProbeTimeout bounds the TCP dial used to detect internet access.
const connectivityProbeTimeout = 2 * time.Second

// NetworkCmd prints the network section of `allbctl status` on its own.
var NetworkCmd = &cobra.Command{
	Use:   "network",
	Short: "Display network interface information",
	Long: `Display network interface information including IP addresses, router, connection type, VPN status, DNS, and connectivity.

This is the same output shown in the 'Network:' section of 'allbctl status'.`,
	Args: noArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := commandContext(cmd)
		ctx, span := otel.Tracer("github.com/aallbrig/allbctl").Start(ctx, "status.network")
		defer span.End()
		if jsonRequested() {
			data := gatherNetworkData(ctx)
			return emitJSON(cmd, outputschema.KindStatusNetwork, &data)
		}
		PrintNetworkInfo(ctx)
		return nil
	},
}

// NetworkDetails holds comprehensive network information
type NetworkDetails struct {
	Interfaces     []InterfaceInfo
	VPNActive      bool
	VPNInterface   *InterfaceInfo
	PrimaryIface   *InterfaceInfo
	DefaultGateway string
	DNSServers     []string
	VPNDNSServers  []string
	PublicIP       string
	InternetOK     bool
	WiFiDetails    *WiFiInfo
}

// InterfaceInfo holds interface details
type InterfaceInfo struct {
	Name       string
	IP         string
	Status     string
	IsVPN      bool
	IsLoopback bool
	Gateway    string
}

// WiFiInfo holds WiFi-specific details
type WiFiInfo struct {
	SSID      string
	Frequency string
	Standard  string
	Signal    string
	Quality   string
	Speed     string
}

// gatherNetworkData gathers the network details for a document, recording
// the same telemetry as the text output.
func gatherNetworkData(ctx context.Context) output.NetworkData {
	details := gatherNetworkDetails(ctx)
	recordNetworkTelemetry(ctx, details)
	return networkData(details)
}

// PrintNetworkInfo outputs comprehensive network information
func PrintNetworkInfo(ctx context.Context) {
	details := gatherNetworkDetails(ctx)
	fmt.Print(formatNetworkDetails(details))
	recordNetworkTelemetry(ctx, details)
}

func recordNetworkTelemetry(ctx context.Context, details *NetworkDetails) {
	primaryName, primaryIP := "", ""
	if details.PrimaryIface != nil {
		primaryName = details.PrimaryIface.Name
		primaryIP = details.PrimaryIface.IP
	}
	telemetry.Logger.InfoContext(ctx, "status.network",
		"internet_ok", details.InternetOK,
		"vpn_active", details.VPNActive,
		"interface_count", len(details.Interfaces),
		"primary_interface", primaryName,
		"primary_ip", primaryIP,
		"public_ip", details.PublicIP,
		"dns_count", len(details.DNSServers),
	)
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.Bool("network.internet_ok", details.InternetOK),
		attribute.Bool("network.vpn_active", details.VPNActive),
		attribute.Int("network.interface_count", len(details.Interfaces)),
		attribute.String("network.primary_interface", primaryName),
	)
}

// formatNetworkDetails renders the network section exactly as it is printed.
func formatNetworkDetails(details *NetworkDetails) string {
	var b strings.Builder
	writePrimaryInterface(&b, details)
	writeVPNStatus(&b, details)
	writeDNS(&b, details)
	writeConnectivity(&b, details)
	writeOtherInterfaces(&b, details)
	return b.String()
}

func writePrimaryInterface(b *strings.Builder, details *NetworkDetails) {
	primary := details.PrimaryIface
	if primary == nil {
		return
	}
	b.WriteString("Network:\n")
	fmt.Fprintf(b, "  Primary Interface: %s (%s)\n", primary.Name, primary.IP)
	for _, line := range formatWiFiLines(details.WiFiDetails) {
		fmt.Fprintf(b, "    %s\n", line)
	}
	if primary.Gateway != "" {
		fmt.Fprintf(b, "    Gateway: %s\n", primary.Gateway)
	}
	b.WriteString("\n")
}

// formatWiFiLines returns the (unindented) WiFi lines shown under the
// primary interface: one naming the network, one with speed and signal.
func formatWiFiLines(wifi *WiFiInfo) []string {
	if wifi == nil {
		return nil
	}

	var lines []string
	if wifi.SSID != "" {
		line := "WiFi: " + wifi.SSID
		if wifi.Frequency != "" {
			line += " @ " + wifi.Frequency
		}
		if wifi.Standard != "" {
			line += " (" + wifi.Standard + ")"
		}
		lines = append(lines, line)
	}

	var link []string
	if wifi.Speed != "" {
		link = append(link, "Speed: "+wifi.Speed)
	}
	if wifi.Signal != "" {
		signal := "Signal: " + wifi.Signal
		if wifi.Quality != "" {
			signal += " (" + wifi.Quality + ")"
		}
		link = append(link, signal)
	}
	if len(link) > 0 {
		lines = append(lines, strings.Join(link, " | "))
	}
	return lines
}

func writeVPNStatus(b *strings.Builder, details *NetworkDetails) {
	vpn := details.VPNInterface
	if !details.VPNActive || vpn == nil {
		return
	}
	fmt.Fprintf(b, "  VPN Active: ✓ %s (%s)\n", vpn.Name, vpn.IP)
	if vpn.Gateway != "" {
		fmt.Fprintf(b, "    Gateway: %s\n", vpn.Gateway)
	}
	b.WriteString("    Status: Traffic routed via VPN\n")
	b.WriteString("\n")
}

func writeDNS(b *strings.Builder, details *NetworkDetails) {
	if len(details.DNSServers) == 0 && len(details.VPNDNSServers) == 0 {
		return
	}
	b.WriteString("  DNS:\n")
	if len(details.DNSServers) > 0 {
		fmt.Fprintf(b, "    System: %s\n", strings.Join(details.DNSServers, ", "))
	}
	if len(details.VPNDNSServers) > 0 {
		fmt.Fprintf(b, "    VPN: %s\n", strings.Join(details.VPNDNSServers, ", "))
	}
	b.WriteString("\n")
}

func writeConnectivity(b *strings.Builder, details *NetworkDetails) {
	b.WriteString("  Connectivity:\n")
	if details.PublicIP != "" {
		fmt.Fprintf(b, "    Public IP: %s\n", details.PublicIP)
	}
	if details.InternetOK {
		b.WriteString("    Internet: ✓ Connected\n")
	} else {
		b.WriteString("    Internet: ✗ No connection\n")
	}
}

func writeOtherInterfaces(b *strings.Builder, details *NetworkDetails) {
	others := otherInterfaces(details)
	if len(others) == 0 {
		return
	}
	b.WriteString("\n")
	b.WriteString("  Other Interfaces:\n")
	for _, iface := range others {
		value := iface.IP
		if iface.Status == ifaceStatusDown {
			value = iface.Status
		}
		fmt.Fprintf(b, "    %s: %s\n", iface.Name, value)
	}
}

// otherInterfaces returns every interface that is neither the primary nor
// the active VPN interface.
func otherInterfaces(details *NetworkDetails) []InterfaceInfo {
	others := []InterfaceInfo{}
	for _, iface := range details.Interfaces {
		if details.PrimaryIface != nil && iface.Name == details.PrimaryIface.Name {
			continue
		}
		if details.VPNInterface != nil && iface.Name == details.VPNInterface.Name {
			continue
		}
		others = append(others, iface)
	}
	return others
}

// gatherNetworkDetails collects comprehensive network information
func gatherNetworkDetails(ctx context.Context) *NetworkDetails {
	details := &NetworkDetails{
		Interfaces: listInterfaces(ctx),
	}

	// Detect primary and VPN interfaces
	detectPrimaryInterface(ctx, details)
	detectVPNInterface(details)

	// Get gateway information
	details.DefaultGateway = routerIP(ctx)
	if details.PrimaryIface != nil {
		details.PrimaryIface.Gateway = details.DefaultGateway
		details.WiFiDetails = getWiFiDetails(ctx, details.PrimaryIface.Name)
	}
	if details.VPNInterface != nil {
		details.VPNInterface.Gateway = getVPNGateway(ctx, details.VPNInterface.Name)
	}

	details.DNSServers, details.VPNDNSServers = getDNSServers(ctx)

	details.InternetOK = checkInternetConnectivity(ctx)
	details.PublicIP = publicIPOf(ctx, details)

	return details
}

// listInterfaces returns every network interface with its first IPv4
// address. An interface without one is reported as DOWN.
func listInterfaces(ctx context.Context) []InterfaceInfo {
	interfaces := []InterfaceInfo{}

	netIfaces, err := psnet.InterfacesWithContext(ctx)
	if err != nil {
		return interfaces
	}

	for _, iface := range netIfaces {
		addrs := make([]string, 0, len(iface.Addrs))
		for _, addr := range iface.Addrs {
			addrs = append(addrs, addr.Addr)
		}
		interfaces = append(interfaces, newInterfaceInfo(iface.Name, iface.Flags, addrs))
	}
	return interfaces
}

// newInterfaceInfo builds the display record for one interface from its
// name, flags and addresses.
func newInterfaceInfo(name string, flags, addrs []string) InterfaceInfo {
	info := InterfaceInfo{
		Name:       name,
		Status:     ifaceStatusUp,
		IsVPN:      isVPNInterface(name),
		IsLoopback: slices.Contains(flags, "loopback"),
	}

	for _, addr := range addrs {
		if !strings.Contains(addr, ":") { // Skip IPv6
			info.IP = addr
			break
		}
	}
	if info.IP == "" {
		info.Status = ifaceStatusDown
	}
	return info
}

// isVPNInterface checks if an interface is a VPN tunnel
func isVPNInterface(name string) bool {
	vpnPrefixes := []string{"tun", "tap", "wg", "ppp", "vpn"}
	for _, prefix := range vpnPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// detectPrimaryInterface finds the primary network interface
func detectPrimaryInterface(ctx context.Context, details *NetworkDetails) {
	if runtime.GOOS != goosLinux {
		details.PrimaryIface = firstUsableInterface(details.Interfaces)
		return
	}

	// On Linux, the default route names the primary interface.
	routes, err := proc.OutputString(ctx, "ip", "route")
	if err != nil {
		return
	}
	primaryName := parseDefaultRouteInterface(routes)
	for i := range details.Interfaces {
		if details.Interfaces[i].Name == primaryName {
			details.PrimaryIface = &details.Interfaces[i]
			return
		}
	}
}

// firstUsableInterface picks the first interface that is up and is neither
// a loopback nor a VPN tunnel. It is the fallback for platforms where the
// routing table is not consulted.
func firstUsableInterface(interfaces []InterfaceInfo) *InterfaceInfo {
	for i := range interfaces {
		iface := &interfaces[i]
		if iface.Name == "lo" || iface.IsLoopback || iface.IsVPN || iface.Status != ifaceStatusUp {
			continue
		}
		return iface
	}
	return nil
}

// detectVPNInterface finds active VPN interfaces
func detectVPNInterface(details *NetworkDetails) {
	for i := range details.Interfaces {
		iface := &details.Interfaces[i]
		if iface.IsVPN && iface.Status == ifaceStatusUp {
			details.VPNInterface = iface
			details.VPNActive = true
			return
		}
	}
}

// getVPNGateway gets the gateway for a VPN interface
func getVPNGateway(ctx context.Context, ifaceName string) string {
	if runtime.GOOS != goosLinux {
		return ""
	}

	routes, err := proc.OutputString(ctx, "ip", "route")
	if err != nil {
		return ""
	}
	return parseInterfaceRoute(routes, ifaceName)
}

// getWiFiDetails gets WiFi-specific information
func getWiFiDetails(ctx context.Context, ifaceName string) *WiFiInfo {
	if runtime.GOOS != goosLinux {
		return nil
	}

	iwconfig, err := proc.OutputString(ctx, "iwconfig", ifaceName)
	if err != nil {
		return nil
	}
	info := parseIwconfig(iwconfig)

	if link, err := proc.OutputString(ctx, "iw", "dev", ifaceName, "link"); err == nil {
		info.Speed = parseIwLinkSpeed(link)
	}

	if info.SSID == "" {
		return nil
	}
	return info
}

// getDNSServers gets system and VPN DNS servers
func getDNSServers(ctx context.Context) (system, vpn []string) {
	switch runtime.GOOS {
	case goosLinux:
		system, vpn = linuxDNSServers(ctx)
	case goosDarwin:
		if out, err := proc.OutputString(ctx, "scutil", "--dns"); err == nil {
			system = parseScutilDNS(out)
		}
	case goosWindows:
		if out, err := proc.OutputString(ctx, "ipconfig", "/all"); err == nil {
			system = parseIpconfigDNS(out)
		}
	}

	return uniqueStrings(system), uniqueStrings(vpn)
}

// linuxDNSServers asks systemd-resolved first and falls back to
// /etc/resolv.conf when resolvectl is unavailable.
func linuxDNSServers(ctx context.Context) (system, vpn []string) {
	if out, err := proc.OutputString(ctx, "resolvectl", "status"); err == nil {
		return parseResolvectlDNS(out)
	}

	content, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		return nil, nil
	}
	return parseResolvConf(string(content)), nil
}

// connectivityProbeAddress is where the connectivity check connects to:
// Google's public DNS server. Tests point it at a listener of their own.
var connectivityProbeAddress = "8.8.8.8:53"

// checkInternetConnectivity checks if internet is accessible by opening a
// TCP connection to connectivityProbeAddress and closing it again; nothing
// is sent. Pure Go — no subprocess, no OS-specific flags.
func checkInternetConnectivity(ctx context.Context) bool {
	dialer := net.Dialer{Timeout: connectivityProbeTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", connectivityProbeAddress)
	if err != nil {
		return false
	}
	if err := conn.Close(); err != nil {
		telemetry.Logger.DebugContext(ctx, "status.network: closing connectivity probe", "error", err)
	}
	return true
}

// uniqueStrings removes duplicates from string slice
func uniqueStrings(input []string) []string {
	seen := make(map[string]bool)
	result := []string{}

	for _, item := range input {
		if item != "" && !seen[item] {
			seen[item] = true
			result = append(result, item)
		}
	}

	return result
}
