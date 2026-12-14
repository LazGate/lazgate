package installer

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"laz/internal/common/domainname"
	"laz/internal/common/util"
)

// The launcher opens the public TCP connection. The installer performs the TLS
// handshake over that stream using the certificate generated for this panel.
type grpcAddressCheck struct {
	Address netip.Addr `json:"address"`
	Status  string     `json:"status"`
}
type grpcProbeReceipt struct {
	SaveError string             `json:"save_error,omitempty"`
	Targets   []grpcAddressCheck `json:"targets,omitempty"`
	Published []int              `json:"published"`
	DNSFailed bool               `json:"dns_failed,omitempty"`
	Completed []int              `json:"completed,omitempty"`
	Operation util.UUID          `json:"operation"`
	Host      string             `json:"host"`
	Status    string             `json:"status"`
}

func (e *Engine) grpcEndpoint() string {
	if e.state.Status != "done" || e.state.Result == nil {
		return ""
	}
	u, err := url.Parse(e.state.Result.URL)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return ""
	}
	base, ok := strings.CutPrefix(strings.ToLower(u.Hostname()), "admin.")
	if !ok {
		return ""
	}
	host, err := domainname.Host(base)
	if err != nil {
		return ""
	}
	return host
}
func (e *Engine) grpcStatus() string {
	host := e.grpcEndpoint()
	if host == "" {
		return ""
	}
	if e.grpcInProgress {
		return "checking"
	}
	return e.grpcReceipt().Status
}
func (e *Engine) grpcBlocksFinish() bool {
	return e.grpcInProgress || (time.Since(e.launcherSeen) < launcherInterval && e.grpcStatus() == "pending")
}

func (e *Engine) saveGRPCReceipt(receipt grpcProbeReceipt) error {
	if err := atomicJSON(filepath.Join(e.dir, "grpc-check.json"), receipt); err != nil {
		receipt.Status = "failed"
		receipt.SaveError = err.Error()
		e.grpcUnsaved = &receipt
		return err
	}
	e.grpcUnsaved = nil
	return nil
}

func (e *Engine) grpcReceipt() grpcProbeReceipt {
	if r := e.grpcUnsaved; r != nil && r.Operation == e.state.ID && r.Host == e.grpcEndpoint() {
		return *r
	}
	saved := grpcProbeReceipt{}
	host := e.grpcEndpoint()
	raw, err := os.ReadFile(filepath.Join(e.dir, "grpc-check.json"))
	if err == nil && json.Unmarshal(raw, &saved) == nil && saved.Operation == e.state.ID && saved.Host == host {
		switch saved.Status {
		case "pending", "verified", "failed":
			return saved
		}
	}
	return grpcProbeReceipt{Operation: e.state.ID, Host: host, Status: "pending"}
}

// Resolve both DNS record types without filtering them by this host's local
// interfaces. Freeze the result for this attempt; an explicit retry resolves again.
func (e *Engine) prepareGRPCDNS(ctx context.Context, lookup func(context.Context, string) ([]netip.Addr, error)) (grpcProbeReceipt, error) {
	receipt := e.grpcReceipt()
	if receipt.Status != "pending" || len(receipt.Targets) > 0 || len(e.state.Result.GRPCFamilies) == 0 {
		return receipt, nil
	}
	// Family-only receipts predate per-address results. Start their pending
	// attempts with a new snapshot so no untested address inherits success.
	receipt.Completed = nil
	receipt.Published = nil
	ip, err := netip.ParseAddr(receipt.Host)
	addresses := []netip.Addr{ip}
	if err != nil {
		addresses, err = lookup(ctx, receipt.Host)
		if err != nil {
			receipt.DNSFailed = true
			receipt.Status = "failed"
		} else {
			receipt.Published = []int{}
		}
	}
	for _, addr := range addresses {
		receipt.Targets = append(receipt.Targets, grpcAddressCheck{Address: addr, Status: "pending"})
		if receipt.Published != nil && !slices.Contains(receipt.Published, ipFamily(addr)) {
			receipt.Published = append(receipt.Published, ipFamily(addr))
		}
	}
	if len(receipt.Targets) == 0 {
		receipt.Status = "failed"
	}
	return receipt, e.saveGRPCReceipt(receipt)
}

func ipFamily(ip netip.Addr) int {
	if ip.Is4() {
		return 4
	}
	return 6
}
func (r grpcProbeReceipt) nextAddress() netip.Addr {
	for _, target := range r.Targets {
		if target.Status == "pending" {
			return target.Address
		}
	}
	return netip.Addr{}
}
func (e *Engine) grpcFamily(r grpcProbeReceipt) string {
	if addr := r.nextAddress(); addr.IsValid() {
		return strconv.Itoa(ipFamily(addr))
	}
	return ""
}
func (r *grpcProbeReceipt) record(addr netip.Addr, status string) {
	r.Status = status
	if !addr.IsValid() {
		return
	} // legacy single-host probe
	for i := range r.Targets {
		if r.Targets[i].Address == addr {
			r.Targets[i].Status = status
		}
	}
	r.Status = "verified"
	r.Completed = nil
	for _, family := range []int{4, 6} {
		seen, verified := false, true
		for _, target := range r.Targets {
			if ipFamily(target.Address) != family {
				continue
			}
			seen = true
			if target.Status != "verified" {
				verified = false
				r.Status = "failed"
			}
		}
		if seen && verified {
			r.Completed = append(r.Completed, family)
		}
	}
	if r.nextAddress().IsValid() {
		r.Status = "pending"
	}
}
func verifyGRPCTLS(conn net.Conn, host string, cert []byte) error {
	trust := x509.NewCertPool()
	if !trust.AppendCertsFromPEM(cert) {
		return fmt.Errorf("invalid panel gRPC certificate")
	}
	client := tls.Client(conn, &tls.Config{RootCAs: trust, ServerName: host, NextProtos: []string{"h2"}, MinVersion: tls.VersionTLS12})
	if err := client.Handshake(); err != nil {
		return err
	}
	if client.ConnectionState().NegotiatedProtocol != "h2" {
		return fmt.Errorf("gRPC endpoint did not negotiate HTTP/2")
	}
	return nil
}
func (e *Engine) launcherGRPC(w http.ResponseWriter, r *http.Request) {
	e.launcherGRPCWithCertificate(w, r, "/opt/lazgate/keys/agent-grpc.crt")
}

func (e *Engine) launcherGRPCWithCertificate(w http.ResponseWriter, r *http.Request, certificate string) {
	e.mu.Lock()
	host := e.grpcEndpoint()
	op := e.state.ID
	if r.Method != "POST" || r.Header.Get("Origin") != "" || time.Now().After(e.access.Expires) || !equal(r.Header.Get("Authorization"), "Bearer "+e.access.Secret.String()) || r.Header.Get("X-Lazgate-Operation") != op.String() {
		e.mu.Unlock()
		http.Error(w, "unauthorized", 401)
		return
	}
	if host == "" || e.grpcStatus() != "pending" {
		e.mu.Unlock()
		http.Error(w, "probe is not pending", 409)
		return
	}
	receipt := e.grpcReceipt()
	address := receipt.nextAddress()
	family := e.grpcFamily(receipt)
	if (len(e.state.Result.GRPCFamilies) > 0 && family == "") || r.Header.Get("X-Lazgate-IP-Family") != family || (address.IsValid() && r.Header.Get("X-Lazgate-Probe-Address") != address.String()) {
		e.mu.Unlock()
		http.Error(w, "unexpected address family", http.StatusConflict)
		return
	}
	e.grpcInProgress = true
	e.mu.Unlock()
	status := "failed"
	defer func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.grpcInProgress = false
		if e.state.ID == op {
			receipt.record(address, status)
			_ = e.saveGRPCReceipt(receipt) // A write failure is exposed by grpcReceipt until the user retries.
			e.finished = time.Now()
		}
	}()
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "stream unavailable", 500)
		return
	}
	conn, rw, err := hijacker.Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	if err = conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return
	}
	// No application or agent credentials are sent through this relay.
	if _, err = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: lazgate-grpc-check\r\n\r\n"); err != nil || rw.Flush() != nil {
		return
	}
	cert, err := os.ReadFile(certificate)
	if err == nil && verifyGRPCTLS(conn, host, cert) == nil {
		status = "verified"
	}
}
