package cmd

import (
	"fmt"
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
		entry := proto + ":" + addr[colon+1:]
		listener := portListener{Proto: proto, Local: addr}
		if len(fields) > layout.processField && fields[layout.processField] != "" {
			entry += fmt.Sprintf(" (%s)", fields[layout.processField])
			listener.Owner = fields[layout.processField]
		} else if last := fields[len(fields)-1]; netstatOwnerPattern.MatchString(last) {
			// netstat leaves the State column of a UDP row empty, which
			// shifts "PID/Program name" one column to the left.
			listener.Owner = last
		}
		p.Ports = append(p.Ports, entry)
		p.Listeners = append(p.Listeners, listener)
	}
}

// addLsofListeners records the sockets in macOS `lsof -i<PROTO> -P -n`
// output. proto is the protocol lsof was asked for.
func (p *PortInfo) addLsofListeners(output, proto string) {
	// COMMAND PID USER FD TYPE DEVICE SIZE/OFF NODE NAME
	const commandField, pidField, nameField, minFields = 0, 1, 8, 9

	for _, fields := range dataRows(output, lsofHeaders) {
		if len(fields) < minFields {
			continue
		}
		p.count(proto)
		p.Ports = append(p.Ports, fmt.Sprintf("%s:%s (%s)", proto, fields[nameField], fields[commandField]))
		p.Listeners = append(p.Listeners, portListener{
			Proto: proto, Local: fields[nameField], Owner: fields[commandField], PID: fields[pidField],
		})
	}
}

// addWindowsNetstat records the listeners in Windows `netstat -ano`
// output: TCP rows in the LISTENING state and every UDP row.
func (p *PortInfo) addWindowsNetstat(output string) {
	// Proto  Local Address  Foreign Address  State  PID   (UDP has no State)
	const protoField, localField, stateField, minFields = 0, 1, 3, 4

	for _, fields := range dataRows(output, windowsNetstatHeaders) {
		if len(fields) < minFields {
			continue
		}
		proto := fields[protoField]
		if fields[stateField] != "LISTENING" && proto != "UDP" {
			continue
		}
		p.count(proto)
		p.Ports = append(p.Ports, proto+":"+fields[localField])
		// The PID is the last column of TCP and UDP rows alike.
		p.Listeners = append(p.Listeners, portListener{Proto: proto, Local: fields[localField], PID: fields[len(fields)-1]})
	}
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
		for _, port := range info.Ports {
			fmt.Fprintf(&b, "    %s\n", port)
		}
	}
	return b.String()
}
