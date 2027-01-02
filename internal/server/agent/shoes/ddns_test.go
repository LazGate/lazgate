package shoes

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/common/ddns"
)

// Keep the temporary DNS resolver isolated from gRPC and other package tests.
func TestShoesDNSWait(t *testing.T) {
	if os.Getenv("SHOES_TEST_RESOLVER") != "local" {
		c := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestShoesDNSWait$")
		c.Env = append(os.Environ(), "SHOES_TEST_RESOLVER=local")
		if out, e := c.CombinedOutput(); e != nil {
			t.Fatalf("%v: %s", e, out)
		}
		return
	}
	server, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	var ready atomic.Bool
	go func() {
		buf := make([]byte, 4096)
		for {
			n, from, e := server.ReadFrom(buf)
			if e != nil {
				return
			}
			var query dnsmessage.Message
			if query.Unpack(buf[:n]) != nil || len(query.Questions) != 1 {
				continue
			}
			q := query.Questions[0]
			query.Response = true
			query.RecursionAvailable = true
			a := dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, Type: q.Type}}
			switch q.Type {
			case dnsmessage.TypeA:
				a.Body = &dnsmessage.AResource{A: [4]byte{192, 0, 2, 1}}
			case dnsmessage.TypeAAAA:
				ip := [16]byte{0x20, 1, 0xd, 0xb8}
				if ready.Load() {
					ip[15] = 1
				}
				a.Body = &dnsmessage.AAAAResource{AAAA: ip}
			default:
				continue
			}
			query.Answers = []dnsmessage.Resource{a}
			query.Additionals = nil
			b, e := query.Pack()
			if e != nil {
				return
			}
			if _, e = server.WriteTo(b, from); e != nil {
				return
			}
		}
	}()
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp4", server.LocalAddr().String())
	}}
	state := installState{NodeID: util.New(), Input: InstallRequest{PublicDomain: "node.example.org.", DDNS: &ddns.Installation{EntryID: util.New(), IPMode: "dual", Subdomain: "node", IPv4: "192.0.2.1", IPv6: "2001:db8::1"}}}
	job := state.message("shoes.install.dns_wait")
	installer := new(Installer)
	start := time.Now()
	r, err := installer.Handle(t.Context(), job)
	if !errors.Is(err, ddns.ErrDNSPending) || r.RetryAt.Before(start.Add(15*time.Second)) || len(r.Next) != 0 {
		t.Fatal("stale AAAA advanced installation", r.Status, err)
	}
	ready.Store(true)
	r, err = installer.Handle(t.Context(), job)
	if err != nil || r.Status != queue.StatusApplied || len(r.Next) != 1 || r.Next[0].Type != "shoes.install.ufw_rules" {
		t.Fatal("matching A and AAAA did not resume installation", r.Status, err)
	}
}
