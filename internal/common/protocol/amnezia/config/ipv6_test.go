package awgconfig

import (
	"laz/internal/common/util"
	"net/netip"
	"testing"
)

func TestTunnelIPv6StableAndUnique(t *testing.T) {
	id := util.New()
	server, e := TunnelIPv6(id, "10.8.1.1")
	if e != nil {
		t.Fatal(e)
	}
	client, e := TunnelIPv6(id, "10.8.1.2")
	if e != nil {
		t.Fatal(e)
	}
	repeated, _ := TunnelIPv6(id, "10.8.1.2")
	other, _ := TunnelIPv6(util.New(), "10.8.1.2")
	if client != repeated || client == server || !client.IsPrivate() || !netip.PrefixFrom(server, 64).Contains(client) || netip.PrefixFrom(server, 64).Contains(other) {
		t.Fatal(server, client, repeated, other)
	}
	for _, ip := range []string{"bad", "::1"} {
		if _, e := TunnelIPv6(id, ip); e == nil {
			t.Fatal(ip)
		}
	}
}
