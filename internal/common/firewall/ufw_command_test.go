package firewall

import (
	"net/netip"
	"slices"
	"testing"
)

func TestAllowArgumentsScope(t *testing.T) {
	for _, tt := range []struct {
		name string
		flow Flow
		want []string
	}{
		{
			name: "IPv4 listener",
			flow: Flow{Family: IPv4, Direction: Incoming, Transport: UDP, Port: 443},
			want: []string{"allow", "in", "proto", "udp", "from", "0.0.0.0/0", "to", "0.0.0.0/0", "port", "443"},
		},
		{
			name: "IPv6 listener pinned to its binding",
			flow: Flow{Family: IPv6, Direction: Incoming, Transport: TCP, Port: 8443, Destination: netip.MustParsePrefix("2001:db8::1/128")},
			want: []string{"allow", "in", "proto", "tcp", "from", "::/0", "to", "2001:db8::1/128", "port", "8443"},
		},
		{
			name: "cascade egress",
			flow: Flow{Family: IPv4, Direction: Outgoing, Transport: UDP, Port: 51820, Destination: netip.MustParsePrefix("192.0.2.1/32")},
			want: []string{"allow", "out", "proto", "udp", "from", "0.0.0.0/0", "to", "192.0.2.1/32", "port", "51820"},
		},
		{
			name: "scoped routed traffic",
			flow: Flow{Family: IPv4, Direction: Routed, Input: "awg0", Output: "lz-awg-out", Source: netip.MustParsePrefix("10.77.0.8/24")},
			want: []string{"route", "allow", "in", "on", "awg0", "out", "on", "lz-awg-out", "from", "10.77.0.0/24", "to", "0.0.0.0/0"},
		},
		{name: "unknown transit path", flow: Flow{Family: IPv4, Direction: Routed, Input: "awg0", Source: netip.MustParsePrefix("10.77.0.0/24")}},
		{name: "wide proxy access", flow: Flow{Family: IPv4, Direction: Outgoing, Transport: TCP}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			args, err := AllowArguments(tt.flow)
			if (err != nil) != (tt.want == nil) || !slices.Equal(args, tt.want) {
				t.Fatalf("arguments %q, error %v, want %q", args, err, tt.want)
			}
		})
	}
}
