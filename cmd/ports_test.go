package cmd

import (
	"strings"
	"testing"
)

const sampleSS = `Netid State  Recv-Q Send-Q Local Address:Port Peer Address:Port Process
udp   UNCONN 0      0      127.0.0.53%lo:53   0.0.0.0:*         users:(("systemd-resolve",pid=612,fd=13))
udp   UNCONN 0      0      0.0.0.0:68         0.0.0.0:*
tcp   LISTEN 0      128    0.0.0.0:22         0.0.0.0:*         users:(("sshd",pid=801,fd=3))
tcp   LISTEN 0      128    [::]:22            [::]:*            users:(("sshd",pid=801,fd=4))
`

const sampleLinuxNetstat = `Active Internet connections (only servers)
Proto Recv-Q Send-Q Local Address           Foreign Address         State       PID/Program name
tcp        0      0 0.0.0.0:22              0.0.0.0:*               LISTEN      801/sshd
tcp6       0      0 :::22                   :::*                    LISTEN      801/sshd
udp        0      0 127.0.0.53:53           0.0.0.0:*                           612/systemd-resolve
`

const sampleLsofTCP = `COMMAND   PID USER   FD   TYPE             DEVICE SIZE/OFF NODE NAME
rapportd  501 demo    8u  IPv4 0x1111111111111111      0t0  TCP *:49152 (LISTEN)
node     1234 demo   23u  IPv6 0x2222222222222222      0t0  TCP [::1]:3000 (LISTEN)
`

const sampleLsofUDP = `COMMAND   PID USER   FD   TYPE             DEVICE SIZE/OFF NODE NAME
mDNSRespo 300 demo    6u  IPv4 0x3333333333333333      0t0  UDP *:5353
`

// sampleLsofFullNames has the shape of `lsof +c 0 -iTCP -sTCP:LISTEN -P -n`
// on a busy Mac: a dual-stack listener (one row per address family), a
// command name with spaces (lsof writes them as \x20), and a process whose
// executable file is named after its version.
const sampleLsofFullNames = `COMMAND                       PID USER   FD   TYPE             DEVICE SIZE/OFF NODE NAME
ControlCenter                 750 demo    8u  IPv4 0x4444444444444444      0t0  TCP *:7000 (LISTEN)
ControlCenter                 750 demo    9u  IPv6 0x5555555555555555      0t0  TCP *:7000 (LISTEN)
Example\x20Browser\x20Helper  868 demo   30u  IPv4 0x6666666666666666      0t0  TCP 127.0.0.1:9222 (LISTEN)
2.1.332                      6953 demo   19u  IPv4 0x7777777777777777      0t0  TCP 127.0.0.1:49800 (LISTEN)
nginx                        1183 demo    9u  IPv4 0x8888888888888888      0t0  TCP *:8080 (LISTEN)
nginx                        1656 demo    9u  IPv4 0x9999999999999999      0t0  TCP *:8080 (LISTEN)
`

// samplePsComm has the shape of `ps -o pid=,comm= -p 6953,7001`.
const samplePsComm = ` 6953 exampletool
 7001 /opt/example tools/bin/other tool
`

func TestLsofCommandNamesAreDecoded(t *testing.T) {
	info := &PortInfo{}
	info.addLsofListeners(sampleLsofFullNames, protoTCP)

	if got, want := info.Listeners[2].Owner, "Example Browser Helper"; got != want {
		t.Errorf("Owner = %q, want %q", got, want)
	}
	assertStrings(t, info.Ports[2:3], []string{"tcp:127.0.0.1:9222 (Example Browser Helper, pid 868)"})
}

// TestVersionNamedProcessIsShownByItsCommand covers a tool installed as
// .../versions/2.1.332: lsof reports the executable's file name, which
// says nothing, so the name ps reports is used instead.
func TestVersionNamedProcessIsShownByItsCommand(t *testing.T) {
	assertStrings(t, versionNamedPIDs(sampleLsofFullNames), []string{"6953"})

	names := parsePsCommandNames(samplePsComm)
	if names["6953"] != "exampletool" || names["7001"] != "other tool" {
		t.Errorf("parsePsCommandNames() = %v", names)
	}

	info := &PortInfo{processNames: names}
	info.addLsofListeners(sampleLsofFullNames, protoTCP)
	assertStrings(t, info.Ports[3:4], []string{"tcp:127.0.0.1:49800 (exampletool, pid 6953)"})
	if got := info.Listeners[3].Owner; got != "exampletool" {
		t.Errorf("Owner = %q, want exampletool in the JSON view too", got)
	}

	unresolved := &PortInfo{}
	unresolved.addLsofListeners(sampleLsofFullNames, protoTCP)
	assertStrings(t, unresolved.Ports[3:4], []string{"tcp:127.0.0.1:49800 (2.1.332, pid 6953)"})
}

func TestLooksLikeVersion(t *testing.T) {
	for name, want := range map[string]bool{
		"2.1.332": true, "v1.2": true, "10.0.0.1": true,
		"node": false, "python3.12": false, "Rider.Backend": false, "7": false, "": false,
	} {
		if got := looksLikeVersion(name); got != want {
			t.Errorf("looksLikeVersion(%q) = %v, want %v", name, got, want)
		}
	}
}

// TestDualStackListenersAreCollapsedInText verifies the text view shows a
// listener bound on IPv4 and IPv6 once, while the counts and the
// structured listeners keep every socket.
func TestDualStackListenersAreCollapsedInText(t *testing.T) {
	info := &PortInfo{}
	info.addLsofListeners(sampleLsofFullNames, protoTCP)

	if info.TCPPorts != 6 || len(info.Listeners) != 6 {
		t.Fatalf("recorded %d sockets, %d listeners; want 6 of each", info.TCPPorts, len(info.Listeners))
	}
	want := strings.Join([]string{
		"Listening Ports:",
		"",
		"  TCP Ports: 6",
		"  UDP Ports: 0",
		"  Total:     6",
		"",
		"  Details:",
		"    tcp:*:7000 (ControlCenter, pid 750) [2 sockets]",
		"    tcp:127.0.0.1:9222 (Example Browser Helper, pid 868)",
		"    tcp:127.0.0.1:49800 (2.1.332, pid 6953)",
		"    tcp:*:8080 (nginx, pid 1183)",
		"    tcp:*:8080 (nginx, pid 1656)",
		"",
	}, "\n")
	assertText(t, formatPortsInfo(info), want)
}

// Windows tools emit CRLF line endings.
const sampleWindowsNetstat = "\r\nActive Connections\r\n\r\n" +
	"  Proto  Local Address          Foreign Address        State           PID\r\n" +
	"  TCP    0.0.0.0:135            0.0.0.0:0              LISTENING       1000\r\n" +
	"  TCP    192.0.2.10:50000       198.51.100.7:443       ESTABLISHED     4321\r\n" +
	"  TCP    [::]:445               [::]:0                 LISTENING       4\r\n" +
	"  UDP    0.0.0.0:5353           *:*                                    2222\r\n"

func TestAddSocketTable(t *testing.T) {
	tests := []struct {
		name      string
		output    string
		layout    socketTableLayout
		wantTCP   int
		wantUDP   int
		wantPorts []string
	}{
		{
			name:    "linux ss -tulpn",
			output:  sampleSS,
			layout:  ssLayout,
			wantTCP: 2,
			wantUDP: 2,
			wantPorts: []string{
				`udp:53 (systemd-resolve, pid 612)`,
				`udp:68`,
				`tcp:22 (sshd, pid 801)`,
				`tcp:22 (sshd, pid 801)`,
			},
		},
		{
			name:    "linux netstat -tulpn",
			output:  sampleLinuxNetstat,
			layout:  linuxNetstatLayout,
			wantTCP: 2,
			wantUDP: 1,
			wantPorts: []string{
				"tcp:22 (sshd, pid 801)",
				"tcp6:22 (sshd, pid 801)",
				"udp:53 (systemd-resolve, pid 612)",
			},
		},
		{
			name:      "header only",
			output:    "Netid State Recv-Q Send-Q Local Address:Port Peer Address:Port Process\n",
			layout:    ssLayout,
			wantPorts: []string{},
		},
		{
			name:      "empty output",
			output:    "",
			layout:    ssLayout,
			wantPorts: []string{},
		},
		{
			name:      "short rows are ignored",
			output:    "tcp LISTEN 0\n",
			layout:    ssLayout,
			wantPorts: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := &PortInfo{Ports: []string{}}
			info.addSocketTable(tt.output, tt.layout)

			if info.TCPPorts != tt.wantTCP || info.UDPPorts != tt.wantUDP {
				t.Errorf("counts = tcp %d, udp %d; want tcp %d, udp %d", info.TCPPorts, info.UDPPorts, tt.wantTCP, tt.wantUDP)
			}
			assertStrings(t, info.Ports, tt.wantPorts)
		})
	}
}

func TestAddLsofListeners(t *testing.T) {
	info := &PortInfo{Ports: []string{}}
	info.addLsofListeners(sampleLsofTCP, protoTCP)
	info.addLsofListeners(sampleLsofUDP, protoUDP)

	if info.TCPPorts != 2 || info.UDPPorts != 1 {
		t.Errorf("counts = tcp %d, udp %d; want tcp 2, udp 1", info.TCPPorts, info.UDPPorts)
	}
	assertStrings(t, info.Ports, []string{
		"tcp:*:49152 (rapportd, pid 501)",
		"tcp:[::1]:3000 (node, pid 1234)",
		"udp:*:5353 (mDNSRespo, pid 300)",
	})
}

// sampleLsofUDPMixed has the shape of `lsof +c 0 -iUDP -P -n` on a Mac with
// a browser open. lsof has no "listening" filter for UDP, so it prints
// every UDP socket: bound ones (listeners), ones connected to a peer
// ("local->remote", e.g. QUIC to a web server) and ones not bound to any
// port yet ("*:*").
const sampleLsofUDPMixed = `COMMAND           PID USER   FD   TYPE             DEVICE SIZE/OFF NODE NAME
mDNSResponder     300 demo    6u  IPv4 0x3333333333333333      0t0  UDP *:5353
mDNSResponder     300 demo    7u  IPv6 0x3333333333333334      0t0  UDP *:5353
ExampleBrowser    868 demo   31u  IPv4 0xaaaaaaaaaaaaaaaa      0t0  UDP 192.0.2.10:57438->198.51.100.7:443
ExampleBrowser    868 demo   32u  IPv6 0xbbbbbbbbbbbbbbbb      0t0  UDP [2001:db8::10]:61000->[2001:db8::7]:443
identityservicesd 410 demo   18u  IPv4 0xcccccccccccccccc      0t0  UDP *:*
sharingd          512 demo   10u  IPv4 0xdddddddddddddddd      0t0  UDP 192.0.2.10:60863
`

// A UDP socket connected to a peer is an outgoing conversation, and one
// with no local port is not bound at all; neither is a listener.
func TestLsofUDPCountsOnlyBoundUnconnectedSockets(t *testing.T) {
	info := &PortInfo{Ports: []string{}}
	info.addLsofListeners(sampleLsofUDPMixed, protoUDP)

	if info.UDPPorts != 3 {
		t.Errorf("udp count = %d; want 3", info.UDPPorts)
	}
	assertStrings(t, info.Ports, []string{
		"udp:*:5353 (mDNSResponder, pid 300)",
		"udp:*:5353 (mDNSResponder, pid 300)",
		"udp:192.0.2.10:60863 (sharingd, pid 512)",
	})
	if got := len(portsData(info).Listeners); got != 3 {
		t.Errorf("JSON listeners = %d; want 3", got)
	}
}

func TestIsLsofListener(t *testing.T) {
	tests := map[string]bool{
		"*:5353":                             true,
		"127.0.0.1:9222":                     true,
		"[::1]:3000":                         true,
		"192.0.2.10:57438->198.51.100.7:443": false,
		"[2001:db8::10]:61000->[2001:db8::7]:443": false,
		"*:*": false,
		"":    false,
	}
	for name, want := range tests {
		if got := isLsofListener(name); got != want {
			t.Errorf("isLsofListener(%q) = %v; want %v", name, got, want)
		}
	}
}

// Windows netstat prints "*:*" as the peer of an unconnected UDP socket; a
// row naming a peer is not a listener. (The Linux tools are asked for
// listening sockets only, with -l, which leaves connected UDP sockets out.)
func TestWindowsNetstatUDPRowWithPeerIsNotAListener(t *testing.T) {
	info := &PortInfo{Ports: []string{}}
	info.addWindowsNetstat("  UDP    0.0.0.0:5353           *:*                                    2222\r\n" +
		"  UDP    [::]:5355              *:*                                    1500\r\n" +
		"  UDP    192.0.2.10:55001       198.51.100.7:443                       4321\r\n")

	if info.UDPPorts != 2 {
		t.Errorf("udp count = %d; want 2", info.UDPPorts)
	}
	assertStrings(t, info.Ports, []string{
		"UDP:0.0.0.0:5353 (pid 2222)",
		"UDP:[::]:5355 (pid 1500)",
	})
}

func TestAddLsofListenersIgnoresNoise(t *testing.T) {
	info := &PortInfo{Ports: []string{}}
	info.addLsofListeners("", protoTCP)
	info.addLsofListeners("COMMAND PID USER FD TYPE DEVICE SIZE/OFF NODE NAME\n", protoTCP)
	info.addLsofListeners("lsof: WARNING: something odd\n", protoTCP)

	if info.TCPPorts != 0 || len(info.Ports) != 0 {
		t.Errorf("expected nothing recorded, got tcp %d ports %q", info.TCPPorts, info.Ports)
	}
}

func TestAddWindowsNetstat(t *testing.T) {
	info := &PortInfo{Ports: []string{}}
	info.addWindowsNetstat(sampleWindowsNetstat)

	if info.TCPPorts != 2 || info.UDPPorts != 1 {
		t.Errorf("counts = tcp %d, udp %d; want tcp 2, udp 1", info.TCPPorts, info.UDPPorts)
	}
	// Established connections are not listeners and must be left out.
	assertStrings(t, info.Ports, []string{
		"TCP:0.0.0.0:135 (pid 1000)",
		"TCP:[::]:445 (pid 4)",
		"UDP:0.0.0.0:5353 (pid 2222)",
	})
}

func TestFormatPortsInfo(t *testing.T) {
	t.Run("with listeners", func(t *testing.T) {
		got := formatPortsInfo(&PortInfo{TCPPorts: 2, UDPPorts: 1, Ports: []string{"tcp:22 (sshd)", "tcp:80", "udp:53"}})
		want := strings.Join([]string{
			"Listening Ports:",
			"",
			"  TCP Ports: 2",
			"  UDP Ports: 1",
			"  Total:     3",
			"",
			"  Details:",
			"    tcp:22 (sshd)",
			"    tcp:80",
			"    udp:53",
			"",
		}, "\n")
		assertText(t, got, want)
	})

	t.Run("without listeners omits details", func(t *testing.T) {
		got := formatPortsInfo(&PortInfo{Ports: []string{}})
		want := "Listening Ports:\n\n  TCP Ports: 0\n  UDP Ports: 0\n  Total:     0\n"
		assertText(t, got, want)
	})
}
