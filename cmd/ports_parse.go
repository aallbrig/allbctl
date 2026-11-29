package cmd

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Parsers for the socket-listing tools behind `status ports`. They are pure
// so they can be tested with captured output from each platform.

// socketTableLayout describes a whitespace-separated socket table in which
// each row is one listener: Linux `ss -tulpn` and `netstat -tulpn`.
type socketTableLayout struct {
	// headerPrefixes mark the rows to skip.
	headerPrefixes []string
	// minFields is the fewest columns a data row has.
	minFields int
	// addrField is the column holding "address:port".
	addrField int
	// processField is the column naming the owning process, when present.
	processField int
}

var (
	// Netid State Recv-Q Send-Q Local Address:Port Peer Address:Port Process
	ssLayout = socketTableLayout{
		headerPrefixes: []string{"Netid", "State"},
		minFields:      5,
		addrField:      4,
		processField:   6,
	}
	// Proto Recv-Q Send-Q Local Address Foreign Address State PID/Program name
	linuxNetstatLayout = socketTableLayout{
		headerPrefixes: []string{"Active", "Proto"},
		minFields:      4,
		addrField:      3,
		processField:   6,
	}
	windowsNetstatHeaders = []string{"Active", "Proto"}
	lsofHeaders           = []string{"COMMAND"}
)

// dataRows splits tool output into rows of fields, dropping blank lines and
// any line starting with one of headerPrefixes.
func dataRows(output string, headerPrefixes []string) [][]string {
	var rows [][]string
	for line := range strings.SplitSeq(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || hasAnyPrefix(line, headerPrefixes) {
			continue
		}
		rows = append(rows, strings.Fields(line))
	}
	return rows
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

// count tallies one listener under its protocol; proto is matched
// case-insensitively by prefix so "tcp", "tcp6" and "TCP" all count as TCP.
func (p *PortInfo) count(proto string) {
	switch lower := strings.ToLower(proto); {
	case strings.HasPrefix(lower, protoTCP):
		p.TCPPorts++
	case strings.HasPrefix(lower, protoUDP):
		p.UDPPorts++
	}
}

// addSocketTable records the listeners in Linux `ss -tulpn` or
// `netstat -tulpn` output.
func (p *PortInfo) addSocketTable(output string, layout socketTableLayout) {
	for _, fields := range dataRows(output, layout.headerPrefixes) {
		if len(fields) < layout.minFields {
			continue
		}
		proto := fields[0]
		p.count(proto)

		// The port follows the last colon: "0.0.0.0:22", "[::]:22", "*:68".
		addr := fields[layout.addrField]
		colon := strings.LastIndex(addr, ":")
		if colon < 0 {
			continue
		}
		listener := portListener{Proto: proto, Local: addr}
		if len(fields) > layout.processField && fields[layout.processField] != "" {
			listener.Owner = fields[layout.processField]
		} else if last := fields[len(fields)-1]; netstatOwnerPattern.MatchString(last) {
			// netstat leaves the State column of a UDP row empty, which
			// shifts "PID/Program name" one column to the left.
			listener.Owner = last
		}
		p.add(proto+":"+addr[colon+1:], listener)
	}
}

// add records one listener and its display line, "<socket> (<process>, pid
// <pid>)" with whatever of the owner the tool reported.
func (p *PortInfo) add(socket string, listener portListener) {
	p.Ports = append(p.Ports, socket+ownerSuffix(listener))
	p.Listeners = append(p.Listeners, listener)
}

// ownerSuffix renders a listener's owner the same way on every platform,
// whichever notation the tool used.
func ownerSuffix(listener portListener) string {
	process, pid := listenerOwner(listener)
	switch {
	case process != nil && pid != nil:
		return fmt.Sprintf(" (%s, pid %d)", *process, *pid)
	case process != nil:
		return fmt.Sprintf(" (%s)", *process)
	case pid != nil:
		return fmt.Sprintf(" (pid %d)", *pid)
	default:
		return ""
	}
}

// COMMAND PID USER FD TYPE DEVICE SIZE/OFF NODE NAME
const lsofCommandField, lsofPIDField, lsofNameField, lsofMinFields = 0, 1, 8, 9

// addLsofListeners records the sockets in macOS `lsof +c 0 -i<PROTO> -P -n`
// output. proto is the protocol lsof was asked for.
func (p *PortInfo) addLsofListeners(output, proto string) {
	for _, fields := range dataRows(output, lsofHeaders) {
		if len(fields) < lsofMinFields || !isLsofListener(fields[lsofNameField]) {
			continue
		}
		p.count(proto)
		pid := fields[lsofPIDField]
		command := cmp.Or(p.processNames[pid], unescapeLsof(fields[lsofCommandField]))
		p.add(proto+":"+fields[lsofNameField], portListener{
			Proto: proto, Local: fields[lsofNameField], Owner: command, PID: pid,
		})
	}
}

// isLsofListener reports whether lsof's NAME column describes a socket that
// can receive from anyone: bound to a local port and not connected to a
// peer. `lsof -iUDP` has no listening filter, so it also prints connected
// sockets ("192.0.2.10:57438->198.51.100.7:443") and sockets not bound to
// any port ("*:*").
func isLsofListener(name string) bool {
	if strings.Contains(name, "->") {
		return false
	}
	colon := strings.LastIndex(name, ":")
	return colon >= 0 && name[colon+1:] != "" && name[colon+1:] != "*"
}

// lsofEscape matches the \xNN form lsof gives a byte it will not print as
// is; a space in a command name arrives as \x20.
var lsofEscape = regexp.MustCompile(`\\x[0-9a-fA-F]{2}`)

func unescapeLsof(text string) string {
	return lsofEscape.ReplaceAllStringFunc(text, func(escape string) string {
		code, err := strconv.ParseUint(escape[2:], 16, 8)
		if err != nil {
			return escape
		}
		return string(rune(code))
	})
}

// versionPattern matches a name that is only a version number.
var versionPattern = regexp.MustCompile(`^v?\d+(\.\d+)+$`)

// looksLikeVersion reports whether a process name is a bare version
// number. lsof reports the name of the executable file, and tools that
// install each release as ".../versions/2.1.332" get that as their name.
func looksLikeVersion(name string) bool {
	return versionPattern.MatchString(name)
}

// versionNamedPIDs lists the processes in lsof output whose command name
// says nothing about what they are.
func versionNamedPIDs(lsofOutputs ...string) []string {
	var pids []string
	for _, output := range lsofOutputs {
		for _, fields := range dataRows(output, lsofHeaders) {
			if len(fields) < lsofMinFields || !looksLikeVersion(fields[lsofCommandField]) {
				continue
			}
			if pid := fields[lsofPIDField]; !slices.Contains(pids, pid) {
				pids = append(pids, pid)
			}
		}
	}
	return pids
}

// parsePsCommandNames reads `ps -o pid=,comm= -p <pids>` output into a
// name per process ID. comm is the command as it was invoked, possibly a
// path with spaces; its last element is the name.
func parsePsCommandNames(output string) map[string]string {
	names := map[string]string{}
	for line := range strings.SplitSeq(output, "\n") {
		pid, command, found := strings.Cut(strings.TrimSpace(line), " ")
		if !found {
			continue
		}
		command = strings.TrimSpace(command)
		if slash := strings.LastIndex(command, "/"); slash >= 0 {
			command = command[slash+1:]
		}
		if command != "" && !looksLikeVersion(command) {
			names[pid] = command
		}
	}
	return names
}

// addWindowsNetstat records the listeners in Windows `netstat -ano`
// output: TCP rows in the LISTENING state and UDP rows without a peer.
func (p *PortInfo) addWindowsNetstat(output string) {
	// Proto  Local Address  Foreign Address  State  PID   (UDP has no State)
	const protoField, localField, peerField, stateField, minFields = 0, 1, 2, 3, 4

	for _, fields := range dataRows(output, windowsNetstatHeaders) {
		if len(fields) < minFields {
			continue
		}
		proto := fields[protoField]
		// netstat prints "*:*" as the peer of an unconnected UDP socket.
		listening := fields[stateField] == "LISTENING"
		if proto == "UDP" {
			listening = fields[peerField] == "*:*"
		}
		if !listening {
			continue
		}
		p.count(proto)
		// The PID is the last column of TCP and UDP rows alike.
		p.add(proto+":"+fields[localField], portListener{Proto: proto, Local: fields[localField], PID: fields[len(fields)-1]})
	}
}

// collapseRepeats merges identical lines, keeping the order of first
// appearance and noting how many sockets a merged line
// stands for. A dual-stack listener is two sockets (IPv4 and IPv6) that
// read the same.
func collapseRepeats(lines []string) []string {
	counts := make(map[string]int, len(lines))
	var unique []string
	for _, line := range lines {
		if counts[line] == 0 {
			unique = append(unique, line)
		}
		counts[line]++
	}
	for i, line := range unique {
		if counts[line] > 1 {
			unique[i] = fmt.Sprintf("%s [%d sockets]", line, counts[line])
		}
	}
	return unique
}

// formatPortsInfo renders the `status ports` output.
func formatPortsInfo(info *PortInfo) string {
	var b strings.Builder
	b.WriteString("Listening Ports:\n\n")
	fmt.Fprintf(&b, "  TCP Ports: %d\n", info.TCPPorts)
	fmt.Fprintf(&b, "  UDP Ports: %d\n", info.UDPPorts)
	fmt.Fprintf(&b, "  Total:     %d\n", info.TCPPorts+info.UDPPorts)

	if len(info.Ports) > 0 {
		b.WriteString("\n  Details:\n")
		for _, port := range collapseRepeats(info.Ports) {
			fmt.Fprintf(&b, "    %s\n", port)
		}
	}
	return b.String()
}
