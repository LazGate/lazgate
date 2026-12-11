package installer

import (
	"encoding/json"
	"laz/internal/common/util"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The launcher and the browser have different lifetimes. Only the authenticated
// launcher refreshes this timestamp, so an open browser cannot keep it alive.
const launcherInterval = 15 * time.Second

func (e *Engine) launcherHeartbeat(w http.ResponseWriter, r *http.Request) {
	cmd := e.launcherRequest(w, r)
	if cmd == nil {
		return
	}
	// Recovery can run even if the SSH tunnel closes after delivering the
	// proof. The browser remains able to poll while network probes run.
	if err := cmd.Run(); err != nil {
		http.Error(w, "SSH confirmation failed", http.StatusConflict)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (e *Engine) launcherRequest(w http.ResponseWriter, r *http.Request) *exec.Cmd {
	e.mu.Lock()
	defer e.mu.Unlock()
	if r.Method != http.MethodPost || r.Header.Get("Origin") != "" ||
		time.Now().After(e.access.Expires) || !equal(r.Header.Get("Authorization"), "Bearer "+e.access.Secret.String()) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return nil
	}
	var input struct {
		ID      util.UUID `json:"id"`
		Attempt util.UUID `json:"attempt"`
		Proof   string    `json:"proof"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&input) != nil || input.ID != e.state.ID {
		http.Error(w, "operation identity mismatch", http.StatusConflict)
		return nil
	}
	e.launcherSeen = time.Now()
	// A live launcher can stay attached throughout a long installation.
	e.access.Expires = e.launcherSeen.Add(AccessTTL)
	receipt, err := e.ufwReceipt()
	if err != nil {
		http.Error(w, "cannot read UFW receipt", 500)
		return nil
	}
	if !input.Attempt.IsZero() && (!receipt.pending() || input.Attempt != receipt.ID) {
		http.Error(w, "SSH confirmation expired", http.StatusConflict)
		return nil
	}
	if !receipt.pending() && e.grpcStatus() == "pending" {
		dns, err := e.prepareGRPCDNS(r.Context(), publishedGRPCAddresses)
		if err != nil {
			http.Error(w, "cannot save DNS check", 500)
			return nil
		}
		if dns.Status == "failed" {
			w.WriteHeader(http.StatusNoContent)
			return nil
		}
		w.Header().Set("Content-Type", "text/plain")
		target := e.grpcEndpoint()
		if address := dns.nextAddress(); address.IsValid() {
			target = address.String()
		}
		_, _ = w.Write([]byte("grpc" + e.grpcFamily(dns) + " " + target))
		return nil
	}
	if !receipt.pending() {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	if input.Attempt.IsZero() {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(receipt.ID.String()))
		return nil
	}
	if len(input.Proof) != 64 {
		http.Error(w, "invalid SSH proof", http.StatusBadRequest)
		return nil
	}
	cmd := exec.Command("/usr/bin/python3", filepath.Join(e.runtimeDir, "ufw_activation.py"), "confirm", receipt.ID.String())
	cmd.Stdin = strings.NewReader(input.Proof)
	return cmd
}
