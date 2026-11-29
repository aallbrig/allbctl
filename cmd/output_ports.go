package cmd

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/aallbrig/allbctl/pkg/output"
)

const maxPortNumber = 65535

var (
	// ssOwnerPattern reads the first process of an ss "Process" column:
	// users:(("sshd",pid=812,fd=3)).
	ssOwnerPattern = regexp.MustCompile(`\("([^"]+)",pid=(\d+)`)
	// netstatOwnerPattern reads a Linux netstat "PID/Program name" column:
	// 812/sshd.
	netstatOwnerPattern = regexp.MustCompile(`^(\d+)/(.+)$`)
)

// portsData converts the listening sockets. Sockets of a protocol other
// than TCP and UDP are not part of the counts and are left out.
func portsData(info *PortInfo) output.PortsData {
	data := output.PortsData{
		TCPCount:   info.TCPPorts,
		UDPCount:   info.UDPPorts,
		TotalCount: info.TCPPorts + info.UDPPorts,
	}
	for _, listener := range info.Listeners {
		protocol := listenerProtocol(listener.Proto)
		if protocol == "" {
			continue
		}
		address, port := splitLocalAddress(listener.Local)
		process, pid := listenerOwner(listener)
		data.Listeners = append(data.Listeners, output.Listener{
			Protocol: protocol,
			Address:  address,
			Port:     port,
			Process:  process,
			PID:      pid,
		})
	}
	return data
}

// listenerProtocol maps a protocol column ("tcp", "tcp6", "UDP") to tcp or
// udp, or "" for anything else. It mirrors PortInfo.count.
func listenerProtocol(proto string) string {
	switch lower := strings.ToLower(proto); {
	case strings.HasPrefix(lower, protoTCP):
		return output.ProtocolTCP
	case strings.HasPrefix(lower, protoUDP):
		return output.ProtocolUDP
	default:
		return ""
	}
}

// splitLocalAddress separates "0.0.0.0:22", "[::]:22" or "*:68" into the
// address and the port. The port is nil when it is not a number, as in
// "*:*".
func splitLocalAddress(local string) (address string, port *int) {
	colon := strings.LastIndex(local, ":")
	if colon < 0 {
		return local, nil
	}
	address = local[:colon]
	if number, err := strconv.Atoi(local[colon+1:]); err == nil && number >= 0 && number <= maxPortNumber {
		port = &number
	}
	return address, port
}

// listenerOwner reads the owning process name and ID out of whichever
// notation the socket-listing tool used. Either is nil when not reported,
// which is the norm for sockets of other users.
func listenerOwner(listener portListener) (process *string, pid *int) {
	name, pidText := listener.Owner, listener.PID
	if match := ssOwnerPattern.FindStringSubmatch(listener.Owner); match != nil {
		name, pidText = match[1], match[2]
	} else if match := netstatOwnerPattern.FindStringSubmatch(listener.Owner); match != nil {
		pidText, name = match[1], match[2]
	}

	if number, err := strconv.Atoi(pidText); err == nil && number >= 0 {
		pid = &number
	}
	// netstat prints "-" for a process it may not see.
	return output.String(strings.TrimSpace(name), "-"), pid
}
