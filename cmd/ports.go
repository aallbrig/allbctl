package cmd

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"

	"github.com/spf13/cobra"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/aallbrig/allbctl/pkg/outputschema"
	"github.com/aallbrig/allbctl/pkg/proc"
	"github.com/aallbrig/allbctl/pkg/telemetry"
)

// Lower-case protocol names, as printed for Linux and macOS listeners.
const (
	protoTCP = "tcp"
	protoUDP = "udp"
)

// PortsCmd prints the listening TCP/UDP ports and what owns them.
var PortsCmd = &cobra.Command{
	Use:   "ports",
	Short: "Display listening ports",
	Long:  `Display count of listening TCP/UDP ports and details about what's listening.`,
	Args:  noArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := commandContext(cmd)
		ctx, span := otel.Tracer("github.com/aallbrig/allbctl").Start(ctx, "status.ports")
		defer span.End()
		if jsonRequested() {
			data := portsData(gatherListeningPorts(ctx))
			return emitJSON(cmd, outputschema.KindStatusPorts, &data)
		}
		PrintPortsInfo(ctx)
		return nil
	},
}

// PortInfo is the set of listening sockets found on the host.
type PortInfo struct {
	TCPPorts int
	UDPPorts int
	// Ports holds one display line per listener, e.g.
	// "tcp:22 (sshd, pid 801)".
	Ports []string
	// Listeners holds the same listeners field by field, for the JSON output.
	Listeners []portListener
	// processNames overrides, by process ID, the command name the
	// socket-listing tool reports when that name is uninformative.
	processNames map[string]string
}

// portListener is one listening socket as the platform's tool printed it.
// A field the tool does not report is empty.
type portListener struct {
	// Proto is the protocol column, e.g. "tcp", "tcp6" or "UDP".
	Proto string
	// Local is the local address with its port, e.g. "0.0.0.0:22",
	// "[::]:22" or "*:68".
	Local string
	// Owner names the owning process, in the tool's own notation:
	// `users:(("sshd",pid=812,fd=3))` for ss, "812/sshd" for netstat, the
	// bare command name for lsof.
	Owner string
	// PID is the owning process ID where the tool has a column for it.
	PID string
}

// PrintPortsInfo prints the listening-port counts followed by one line per
// listener.
func PrintPortsInfo(ctx context.Context) {
	info := gatherListeningPorts(ctx)
	fmt.Print(formatPortsInfo(info))

	telemetry.Logger.InfoContext(ctx, "status.ports",
		"tcp_ports", info.TCPPorts,
		"udp_ports", info.UDPPorts,
		"total_ports", info.TCPPorts+info.UDPPorts,
	)
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.Int("ports.tcp", info.TCPPorts),
		attribute.Int("ports.udp", info.UDPPorts),
		attribute.Int("ports.total", info.TCPPorts+info.UDPPorts),
	)
}

// gatherListeningPorts asks the platform's socket-listing tool for the
// listening TCP and UDP sockets.
func gatherListeningPorts(ctx context.Context) *PortInfo {
	info := &PortInfo{Ports: []string{}}

	switch runtime.GOOS {
	case goosLinux:
		gatherLinuxPorts(ctx, info)
	case goosDarwin:
		gatherDarwinPorts(ctx, info)
	case goosWindows:
		gatherWindowsPorts(ctx, info)
	}

	return info
}

// gatherLinuxPorts uses ss, falling back to netstat when ss is missing.
func gatherLinuxPorts(ctx context.Context, info *PortInfo) {
	tool, layout := "ss", ssLayout
	if !proc.Exists(tool) {
		tool, layout = "netstat", linuxNetstatLayout
	}
	if !proc.Exists(tool) {
		return
	}
	if out, err := proc.OutputString(ctx, tool, "-tulpn"); err == nil {
		info.addSocketTable(out, layout)
	}
}

// gatherDarwinPorts uses lsof, once per protocol.
func gatherDarwinPorts(ctx context.Context, info *PortInfo) {
	if !proc.Exists("lsof") {
		return
	}
	// The two tables do not depend on each other.
	var tcp, udp string
	var wg sync.WaitGroup
	wg.Go(func() { tcp = lsofSockets(ctx, "-iTCP", "-sTCP:LISTEN") })
	wg.Go(func() { udp = lsofSockets(ctx, "-iUDP") })
	wg.Wait()

	if pids := versionNamedPIDs(tcp, udp); len(pids) > 0 && proc.Exists("ps") {
		if out, err := proc.OutputString(ctx, "ps", "-o", "pid=,comm=", "-p", strings.Join(pids, ",")); err == nil {
			info.processNames = parsePsCommandNames(out)
		}
	}
	info.addLsofListeners(tcp, protoTCP)
	info.addLsofListeners(udp, protoUDP)
}

// lsofSockets returns lsof's table for one socket selection, or "" when
// lsof fails. "+c 0" prints command names in full instead of their first
// 9 characters; -P and -n keep ports and addresses numeric.
func lsofSockets(ctx context.Context, selection ...string) string {
	args := append([]string{"+c", "0"}, selection...)
	out, err := proc.OutputString(ctx, "lsof", append(args, "-P", "-n")...)
	if err != nil {
		return ""
	}
	return out
}

// gatherWindowsPorts uses netstat.
func gatherWindowsPorts(ctx context.Context, info *PortInfo) {
	if !proc.Exists("netstat") {
		return
	}
	if out, err := proc.OutputString(ctx, "netstat", "-ano"); err == nil {
		info.addWindowsNetstat(out)
	}
}
