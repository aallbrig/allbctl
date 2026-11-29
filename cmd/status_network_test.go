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
			name:  "ipconfig with an IPv6 gateway",
			parse: parseIpconfigGateway,
			output: "   Default Gateway . . . . . . . . . : fe80::1%12\r\n" +
				"                                       192.0.2.1\r\n",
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
