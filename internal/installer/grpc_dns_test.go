package installer

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func TestPublishedGRPCDNSFamilies(t *testing.T) {
	listener, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{})
	server := &dns.Server{PacketConn: listener, NotifyStartedFunc: func() { close(ready) }, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, m *dns.Msg) {
		r := new(dns.Msg)
		r.SetReply(m)
		q := m.Question[0]
		switch q.Name {
		case "alias.test.":
			rr, _ := dns.NewRR("alias.test. 1 IN CNAME a.test.")
			r.Answer = []dns.RR{rr}
		case "missing.test.":
			r.Rcode = dns.RcodeNameError
		case "broken.test.":
			if q.Qtype == dns.TypeAAAA {
				r.Rcode = dns.RcodeServerFailure
			}
		}
		if q.Qtype == dns.TypeA && (q.Name == "a.test." || q.Name == "both.test." || q.Name == "broken.test.") {
			rr, _ := dns.NewRR(q.Name + " 1 IN A 192.0.2.1")
			r.Answer = append(r.Answer, rr)
		}
		if q.Qtype == dns.TypeA && q.Name == "both.test." {
			rr, _ := dns.NewRR("both.test. 1 IN A 192.0.2.2")
			r.Answer = append([]dns.RR{rr, rr}, r.Answer...)
		}
		if q.Qtype == dns.TypeAAAA && (q.Name == "aaaa.test." || q.Name == "both.test.") {
			rr, _ := dns.NewRR(q.Name + " 1 IN AAAA 2001:db8::1")
			r.Answer = append(r.Answer, rr)
		}
		_ = w.WriteMsg(r)
	})}
	go server.ActivateAndServe()
	<-ready
	defer server.Shutdown()
	for _, tc := range []struct {
		name string
		want []string
		fail bool
	}{
		{"a.test", []string{"192.0.2.1"}, false}, {"alias.test", []string{"192.0.2.1"}, false}, {"aaaa.test", []string{"2001:db8::1"}, false}, {"both.test", []string{"192.0.2.1", "192.0.2.2", "2001:db8::1"}, false}, {"missing.test", nil, false}, {"broken.test", nil, true},
	} {
		addresses, err := grpcAddressesAt(t.Context(), listener.LocalAddr().String(), tc.name)
		var got []string
		for _, a := range addresses {
			got = append(got, a.String())
		}
		if (err != nil) != tc.fail || !slices.Equal(got, tc.want) {
			t.Fatalf("%s: families %v error %v", tc.name, got, err)
		}
	}
	silent, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	got, err := resolveGRPCAddresses(ctx, []string{silent.LocalAddr().String(), listener.LocalAddr().String()}, "a.test")
	if err != nil || !slices.Equal(got, []netip.Addr{netip.MustParseAddr("192.0.2.1")}) {
		t.Fatalf("backup resolver: %v %v", got, err)
	}

}
