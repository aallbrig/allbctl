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
				`udp:53 (users:(("systemd-resolve",pid=612,fd=13)))`,
				`udp:68`,
				`tcp:22 (users:(("sshd",pid=801,fd=3)))`,
				`tcp:22 (users:(("sshd",pid=801,fd=4)))`,
			},
		},
		{
			name:    "linux netstat -tulpn",
			output:  sampleLinuxNetstat,
			layout:  linuxNetstatLayout,
			wantTCP: 2,
			wantUDP: 1,
			wantPorts: []string{
				"tcp:22 (801/sshd)",
				"tcp6:22 (801/sshd)",
				"udp:53",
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
		"tcp:*:49152 (rapportd)",
		"tcp:[::1]:3000 (node)",
		"udp:*:5353 (mDNSRespo)",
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
		"TCP:0.0.0.0:135",
		"TCP:[::]:445",
		"UDP:0.0.0.0:5353",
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
