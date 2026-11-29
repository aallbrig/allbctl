package cmd

import "testing"

func Test_GatewayParsers(t *testing.T) {
	tests := []struct {
		name   string
		parse  func(string) (string, bool)
		output string
		want   string
		wantOK bool
	}{
		{
			name:  "ip route",
			parse: parseIPRouteGateway,
			output: "default via 192.0.2.1 dev eth0 proto dhcp metric 100\n" +
				"default via 198.51.100.1 dev wlan0 proto dhcp metric 600\n" +
				"192.0.2.0/24 dev eth0 proto kernel scope link src 192.0.2.10\n",
			want: "192.0.2.1", wantOK: true,
		},
		{
			name:   "ip route without a default route",
			parse:  parseIPRouteGateway,
			output: "192.0.2.0/24 dev eth0 proto kernel scope link src 192.0.2.10\n",
		},
		{
			name:   "ip route with a truncated default line",
			parse:  parseIPRouteGateway,
			output: "default dev\n",
		},
		{
			// A point-to-point default route has no gateway: the word after
			// "dev" is an interface, not an address.
			name:  "ip route whose first default route has no gateway",
			parse: parseIPRouteGateway,
			output: "default dev tun0 scope link\n" +
				"default proto dhcp via 192.0.2.1 dev eth0 metric 100\n",
			want: "192.0.2.1", wantOK: true,
		},
		{
			name:   "ip route mentioning default only in another column",
			parse:  parseIPRouteGateway,
			output: "192.0.2.0/24 via 192.0.2.254 dev default0\n",
		},
		{
			name:  "ipconfig dual-stack prefers the IPv4 gateway on the continuation line",
			parse: parseIpconfigGateway,
			output: "Windows IP Configuration\r\n" +
				"\r\n" +
				"\r\n" +
				"Ethernet adapter Ethernet:\r\n" +
				"\r\n" +
				"   Connection-specific DNS Suffix  . : example.test\r\n" +
				"   IPv6 Address. . . . . . . . . . . : 2001:db8::10\r\n" +
				"   Link-local IPv6 Address . . . . . : fe80::a1b2:c3d4:e5f6:789a%12\r\n" +
				"   IPv4 Address. . . . . . . . . . . : 192.0.2.10\r\n" +
				"   Subnet Mask . . . . . . . . . . . : 255.255.255.0\r\n" +
				"   Default Gateway . . . . . . . . . : fe80::1%12\r\n" +
				"                                       192.0.2.1\r\n" +
				"\r\n" +
				"Ethernet adapter vEthernet (Default Switch):\r\n" +
				"\r\n" +
				"   IPv4 Address. . . . . . . . . . . : 198.51.100.1\r\n" +
				"   Default Gateway . . . . . . . . . :\r\n",
			want: "192.0.2.1", wantOK: true,
		},
		{
			name:  "ipconfig with only an IPv6 gateway",
			parse: parseIpconfigGateway,
			output: "   Default Gateway . . . . . . . . . : fe80::1%12\r\n" +
				"\r\n" +
				"Ethernet adapter Other:\r\n" +
				"   IPv4 Address. . . . . . . . . . . : 198.51.100.7\r\n",
			want: "fe80::1%12", wantOK: true,
		},
		{
			name:  "ipconfig prefers an IPv4 gateway of a later adapter over an IPv6 one",
			parse: parseIpconfigGateway,
			output: "   Default Gateway . . . . . . . . . : fe80::1%12\r\n" +
				"Wireless LAN adapter Wi-Fi:\r\n" +
				"   Default Gateway . . . . . . . . . : 192.0.2.1\r\n",
			want: "192.0.2.1", wantOK: true,
		},
		{
			name:  "ipconfig does not read a later address line as a gateway",
			parse: parseIpconfigGateway,
			output: "   Default Gateway . . . . . . . . . : fe80::1%12\r\n" +
				"   DNS Servers . . . . . . . . . . . : 192.0.2.53\r\n" +
				"                                       192.0.2.54\r\n",
			want: "fe80::1%12", wantOK: true,
		},
		{
			name:  "route get default",
			parse: parseRouteGetGateway,
			output: "   route to: default\n" +
				"destination: default\n" +
				"       mask: default\n" +
				"    gateway: 192.0.2.1\n" +
				"  interface: en0\n",
			want: "192.0.2.1", wantOK: true,
		},
		{
			name:   "route get default without gateway",
			parse:  parseRouteGetGateway,
			output: "route: writing to routing socket: not in table\n",
		},
		{
			name:  "ipconfig",
			parse: parseIpconfigGateway,
			output: "Ethernet adapter Ethernet:\r\n" +
				"   Default Gateway . . . . . . . . . :\r\n" +
				"Wireless LAN adapter Wi-Fi:\r\n" +
				"   IPv4 Address. . . . . . . . . . . : 192.0.2.10\r\n" +
				"   Default Gateway . . . . . . . . . : 192.0.2.1\r\n",
			want: "192.0.2.1", wantOK: true,
		},
		{
			name:   "ipconfig with no gateway",
			parse:  parseIpconfigGateway,
			output: "   Default Gateway . . . . . . . . . :\r\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := tt.parse(tt.output)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("parse() = %q, %v; want %q, %v", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func Test_ParseNetRouteGateway(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   string
		wantOK bool
	}{
		{
			// PowerShell prints a bare object for a single route.
			name:   "one default route",
			output: `{"DestinationPrefix":"0.0.0.0/0","NextHop":"192.0.2.1","RouteMetric":0,"InterfaceMetric":25}` + "\r\n",
			want:   "192.0.2.1", wantOK: true,
		},
		{
			name: "the route with the lowest total metric wins",
			output: `[{"DestinationPrefix":"0.0.0.0/0","NextHop":"192.0.2.1","RouteMetric":0,"InterfaceMetric":50},` +
				`{"DestinationPrefix":"0.0.0.0/0","NextHop":"198.51.100.1","RouteMetric":0,"InterfaceMetric":25},` +
				`{"DestinationPrefix":"0.0.0.0/0","NextHop":"203.0.113.1","RouteMetric":256,"InterfaceMetric":5}]`,
			want: "198.51.100.1", wantOK: true,
		},
		{
			name: "IPv4 is preferred to a cheaper IPv6 route",
			output: `[{"DestinationPrefix":"::/0","NextHop":"fe80::1","RouteMetric":0,"InterfaceMetric":5},` +
				`{"DestinationPrefix":"0.0.0.0/0","NextHop":"192.0.2.1","RouteMetric":0,"InterfaceMetric":25}]`,
			want: "192.0.2.1", wantOK: true,
		},
		{
			name:   "IPv6 only",
			output: `{"DestinationPrefix":"::/0","NextHop":"fe80::1","RouteMetric":256,"InterfaceMetric":25}`,
			want:   "fe80::1", wantOK: true,
		},
		{
			// A VPN tunnel's default route is on-link: it has no gateway.
			name: "on-link routes have no gateway",
			output: `[{"DestinationPrefix":"0.0.0.0/0","NextHop":"0.0.0.0","RouteMetric":0,"InterfaceMetric":1},` +
				`{"DestinationPrefix":"::/0","NextHop":"::","RouteMetric":0,"InterfaceMetric":1},` +
				`{"DestinationPrefix":"0.0.0.0/0","NextHop":"192.0.2.1","RouteMetric":0,"InterfaceMetric":25}]`,
			want: "192.0.2.1", wantOK: true,
		},
		{
			name:   "with a byte order mark",
			output: "\xef\xbb\xbf" + `{"DestinationPrefix":"0.0.0.0/0","NextHop":"192.0.2.1","RouteMetric":0,"InterfaceMetric":25}`,
			want:   "192.0.2.1", wantOK: true,
		},
		{name: "no default route prints nothing", output: "\r\n"},
		{name: "only on-link routes", output: `{"DestinationPrefix":"0.0.0.0/0","NextHop":"0.0.0.0","RouteMetric":0,"InterfaceMetric":1}`},
		{name: "not JSON", output: "Get-NetRoute : The term 'Get-NetRoute' is not recognized"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseNetRouteGateway(tt.output)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("parseNetRouteGateway() = %q, %v; want %q, %v", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

// A German Windows labels the gateway "Standardgateway", which is why
// ipconfig is only the fallback: its parser must not invent an answer.
func Test_ParseIpconfigGateway_LocalizedLabelIsNotMatched(t *testing.T) {
	output := "Ethernet-Adapter Ethernet:\r\n" +
		"   IPv4-Adresse  . . . . . . . . . . : 192.0.2.10\r\n" +
		"   Standardgateway . . . . . . . . . : 192.0.2.1\r\n"
	if got, ok := parseIpconfigGateway(output); ok {
		t.Errorf("parseIpconfigGateway(localized) = %q, want no match", got)
	}
}

func Test_FirstGateway(t *testing.T) {
	found := func(gateway string) func() (string, bool) {
		return func() (string, bool) { return gateway, true }
	}
	missing := func() (string, bool) { return "", false }

	if got := firstGateway(found("192.0.2.1"), found("198.51.100.1")); got != "192.0.2.1" {
		t.Errorf("firstGateway() = %q, want the first source's answer", got)
	}
	if got := firstGateway(missing, found("198.51.100.1")); got != "198.51.100.1" {
		t.Errorf("firstGateway() = %q, want the fallback's answer", got)
	}
	if got := firstGateway(missing, missing); got != statusUnknown {
		t.Errorf("firstGateway() = %q, want %q", got, statusUnknown)
	}
}

func Test_RouterIP_CurrentHost(t *testing.T) {
	// Informational on the real host: a gateway may legitimately be absent
	// (no network), in which case "Unknown" is reported.
	gateway := routerIP(t.Context())
	t.Logf("Default gateway detected as: %s", gateway)

	if gateway == "" {
		t.Error("routerIP() returned an empty string; want an address or \"Unknown\"")
	}
}

func Test_FormatPortsSummary(t *testing.T) {
	if got := formatPortsSummary(0, 0); got != "" {
		t.Errorf("formatPortsSummary(0, 0) = %q, want empty", got)
	}
	if got, want := formatPortsSummary(12, 3), "Ports:     15 listening (TCP: 12, UDP: 3)\n"; got != want {
		t.Errorf("formatPortsSummary(12, 3) = %q, want %q", got, want)
	}
}
