package provisioning

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/apernet/hysteria/extras/v2/obfs"
	"github.com/quic-go/quic-go"

	"laz/internal/common/firewall"
	"laz/internal/common/util"
)

func TestVerifyChangedPortRecordsExternalConnection(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	run := func(ctx context.Context, script string) (string, error) {
		if script == firewall.InspectPublicIPv6 {
			return "GLOBAL6: no", nil
		}
		return fmt.Sprintf("listen: ':7443'\nmasquerade:\n  listenHTTPS: ':%d'\n", port), nil
	}
	prior := []firewall.PlanEntry{{Requirement: firewall.Requirement{Component: "hysteria", Flow: firewall.Flow{Direction: firewall.Incoming, Family: firewall.IPv4, Transport: firewall.UDP, Port: 7443}}}}
	recorder := new(memoryActionRecorder)
	ctx := WithActionRecorder(t.Context(), recorder, util.New(), "hysteria.install.done")
	check := func() error { return VerifyTargetPaths(ctx, run, []string{"hysteria"}, "127.0.0.1", prior) }
	if err = check(); err != nil {
		t.Fatal(err)
	}
	action := recorder.actions[len(recorder.actions)-1]
	if action.State != "done" || !strings.Contains(action.Output, fmt.Sprint(port)) {
		t.Fatalf("missing port evidence: %+v", action)
	}
	listener.Close()
	if err = check(); err == nil {
		t.Fatal("closed target port was accepted")
	}
	if recorder.actions[len(recorder.actions)-1].State != "failed" {
		t.Fatal("failed path was not journaled")
	}
}

func TestUnconfirmedUDPNeverBlocksReleaseOrInstallation(t *testing.T) {
	recorder := new(memoryActionRecorder)
	ctx := WithActionRecorder(t.Context(), recorder, util.New(), "release.confirm")
	run := func(ctx context.Context, script string) (string, error) {
		switch {
		case script == firewall.InspectPublicIPv6:
			return "GLOBAL6: no", nil
		case strings.Contains(script, "LAZGATE_TRAFFIC"):
			return "UNVERIFIED IPv4 UDP/7443", nil
		default:
			return "listen: ':7443'", nil
		}
	}
	if err := VerifyTargetPaths(ctx, run, []string{"hysteria"}, "127.0.0.1", nil); err != nil {
		t.Fatal(err)
	}
	if err := VerifyInstallationPaths(ctx, run, "hysteria", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if recorder.actions[1].State != "unobserved" || recorder.actions[len(recorder.actions)-1].State != "unobserved" {
		t.Fatal("missing traffic must remain visible", recorder.actions)
	}
}

func TestChangedQUICPortReportsMissingReturnPathToPanel(t *testing.T) {
	tlsServer := httptest.NewTLSServer(nil)
	defer tlsServer.Close()
	// A real server sends a QUIC close for the incompatible ALPN. That reply
	// demonstrates UDP reachability without trusting a self-signed certificate.
	listener, err := quic.ListenAddr("127.0.0.1:0", &tls.Config{Certificates: tlsServer.TLS.Certificates, NextProtos: []string{"test-vpn"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.UDPAddr).Port
	run := func(ctx context.Context, script string) (string, error) {
		switch {
		case script == firewall.InspectPublicIPv6:
			return "GLOBAL6: no", nil
		case strings.Contains(script, "LAZGATE_TRAFFIC"):
			return "VERIFIED", nil
		default:
			return fmt.Sprintf("listen: ':%d'", port), nil
		}
	}
	recorder := new(memoryActionRecorder)
	ctx := WithActionRecorder(t.Context(), recorder, util.New(), "release.confirm")
	check := func() error { return VerifyTargetPaths(ctx, run, []string{"hysteria"}, "127.0.0.1", nil) }
	if err = check(); err != nil {
		t.Fatal(err)
	}
	listener.Close()
	if err = check(); err != nil || recorder.actions[len(recorder.actions)-1].State != "unobserved" || !strings.Contains(recorder.actions[len(recorder.actions)-1].Output, "external QUIC response") {
		t.Fatal("missing external return path was not reported", err)
	}
}

func TestHysteriaPortChangeWithSalamander(t *testing.T) {
	const password = "fixture-salamander-secret"
	tlsServer := httptest.NewTLSServer(nil)
	defer tlsServer.Close()
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	wire, err := obfs.WrapPacketConnSalamander(udp, []byte(password))
	if err != nil {
		t.Fatal(err)
	}
	server := quic.Transport{Conn: wire}
	defer server.Close()
	listener, err := server.Listen(&tls.Config{Certificates: tlsServer.TLS.Certificates, NextProtos: []string{"h3"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := udp.LocalAddr().(*net.UDPAddr).Port
	old := []firewall.PlanEntry{{Requirement: firewall.Requirement{Component: "hysteria", Flow: firewall.Flow{Direction: firewall.Incoming, Family: firewall.IPv4, Transport: firewall.UDP, Port: 1}}}}
	for _, tc := range []struct {
		name, key  string
		closed, ok bool
	}{
		{"applied password", password, false, true}, {"different password", "wrong-fixture-secret", false, false}, {"closed new port", password, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.closed {
				listener.Close()
				server.Close()
				udp.Close()
			}
			recorder := new(memoryActionRecorder)
			ctx := WithActionRecorder(t.Context(), recorder, util.New(), "release.confirm")
			run := func(ctx context.Context, script string) (string, error) {
				if script == firewall.InspectPublicIPv6 {
					return "GLOBAL6: no", nil
				}
				if strings.Contains(script, "LAZGATE_TRAFFIC") {
					return "VERIFIED", nil
				}
				return fmt.Sprintf("listen: ':%d'\nobfs:\n  type: salamander\n  salamander:\n    password: %s\n", port, tc.key), nil
			}
			err := VerifyTargetPaths(ctx, run, []string{"hysteria"}, "127.0.0.1", old)
			if err != nil || (recorder.actions[len(recorder.actions)-1].State == "done") != tc.ok || (!tc.ok && recorder.actions[len(recorder.actions)-1].State != "unobserved") {
				t.Fatalf("unexpected external probe result: %v", err)
			}
			if strings.Contains(fmt.Sprint(recorder.actions, err), tc.key) {
				t.Fatal("probe exposed obfuscation password")
			}
		})
	}
}

func TestIdleTransitIsAdvisoryButErrorsBlock(t *testing.T) {
	routes := []firewall.Requirement{{Component: "amnezia", Flow: firewall.Flow{Direction: firewall.Routed, Family: firewall.IPv4, Input: "awg0", Output: "lz-awg-out"}}}
	for _, tc := range []struct {
		out   string
		err   error
		state string
	}{
		{"UNVERIFIED 10.8.1.0/24 awg0 → lz-awg-out", nil, "unobserved"},
		{"VERIFIED", nil, "done"}, {"bad response", nil, "failed"}, {"UNVERIFIED path", fmt.Errorf("SSH failure"), "failed"},
	} {
		rec := new(memoryActionRecorder)
		ctx := WithActionRecorder(t.Context(), rec, util.New(), "release.confirm")
		run := func(context.Context, string) (string, error) { return tc.out, tc.err }
		err := VerifyInstalledTraffic(ctx, run, routes)
		if (err != nil) != (tc.state == "failed") || rec.actions[len(rec.actions)-1].State != tc.state {
			t.Fatal(err, rec.actions)
		}
		if err := VerifyInstalledTraffic(t.Context(), run, routes); (err != nil) != (tc.state == "failed") {
			t.Fatal("without recorder", err)
		}
	}
}

func TestIdleTransitDoesNotHideProxyFailure(t *testing.T) {
	reqs := []firewall.Requirement{{Component: "amnezia", Flow: firewall.Flow{Direction: firewall.Routed, Family: firewall.IPv4, Input: "awg0", Output: "lz-awg-out"}}, {Component: "hysteria"}}
	run := func(ctx context.Context, script string) (string, error) {
		switch {
		case strings.Contains(script, "LAZGATE_TRAFFIC"):
			return "UNVERIFIED awg0 → lz-awg-out", nil
		case script == firewall.InspectPublicIPv6:
			return "GLOBAL6: no", nil
		case strings.Contains(script, "LAZGATE_NATIVE_PROBE"):
			return "", fmt.Errorf("active probe failed")
		default:
			return "listen: ':7443'", nil
		}
	}
	rec := new(memoryActionRecorder)
	ctx := WithActionRecorder(t.Context(), rec, util.New(), "release.confirm")
	if err := VerifyInstalledTraffic(ctx, run, reqs); err == nil || !strings.Contains(err.Error(), "active probe failed") || rec.actions[len(rec.actions)-1].State != "failed" {
		t.Fatal(err, rec.actions)
	}
}
