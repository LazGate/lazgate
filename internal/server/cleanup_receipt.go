package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/url"

	"golang.org/x/crypto/ssh"

	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/encryption"
	httpx "laz/internal/server/common/web"
)

const cleanupReceiptPath = "/api/v1/vpn-cleanup/receipt"

func cleanupProof(key []byte, operation, installation util.UUID, purpose string) string {
	h := hmac.New(sha256.New, key)
	h.Write([]byte("lazgate.cleanup.receipt.v1/" + purpose))
	h.Write(operation.Bytes())
	h.Write(installation.Bytes())
	return hex.EncodeToString(h.Sum(nil))
}

func receiptDelivery(base, secret string) func(util.UUID, util.UUID, provisioning.SSHHostKey) *provisioning.ReceiptDelivery {
	key, err := encryption.ParseKey(secret)
	endpoint, parseErr := url.Parse(base)
	if err != nil || parseErr != nil || (endpoint.Scheme != "https" && endpoint.Scheme != "http") || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.ForceQuery || endpoint.Fragment != "" {
		return nil
	}
	return func(op, installation util.UUID, host provisioning.SSHHostKey) *provisioning.ReceiptDelivery {
		hash := func(purpose string) string {
			h := sha256.Sum256([]byte(cleanupProof(key, op, installation, purpose)))
			return hex.EncodeToString(h[:])
		}
		return &provisioning.ReceiptDelivery{URL: httpx.Subdomain(base, "admin") + cleanupReceiptPath, Operation: op, Installation: installation, HostKey: host,
			Permit: cleanupProof(key, op, installation, "permit/"+string(host)), ProbeHash: hash("ready"), AckHash: hash("ack")}
	}
}

// OpenSSH PROTOCOL.sshsig with the cleanup namespace and ssh-keygen's SHA-512 default.
func validReceiptSignature(host provisioning.SSHHostKey, payload []byte, armored string) bool {
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(host))
	block, rest := pem.Decode([]byte(armored))
	if err != nil || block == nil || len(rest) != 0 || block.Type != "SSH SIGNATURE" || !bytes.HasPrefix(block.Bytes, []byte("SSHSIG")) {
		return false
	}
	var wire struct {
		Version                   uint32
		Public                    []byte
		Namespace, Reserved, Hash string
		Signature                 []byte
	}
	if ssh.Unmarshal(block.Bytes[6:], &wire) != nil || wire.Version != 1 || !bytes.Equal(wire.Public, key.Marshal()) || wire.Namespace != "lazgate-cleanup-receipt" || wire.Reserved != "" || wire.Hash != "sha512" {
		return false
	}
	digest := sha512.Sum512(payload)
	signed := ssh.Marshal(struct {
		Namespace, Reserved, Hash string
		Digest                    []byte
	}{wire.Namespace, "", wire.Hash, digest[:]})
	var sig ssh.Signature
	return ssh.Unmarshal(wire.Signature, &sig) == nil && key.Verify(append([]byte("SSHSIG"), signed...), &sig) == nil
}

func (s *Server) receiveCleanupReceipt(w http.ResponseWriter, r *http.Request) {
	var envelope struct {
		HostKey           provisioning.SSHHostKey `json:"host_key"`
		Permit, Signature string
		Payload           json.RawMessage
	}
	var request struct {
		provisioning.CleanupResult
		Purpose string
	}
	key, err := encryption.ParseKey(s.secretKey)
	if err != nil || json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768)).Decode(&envelope) != nil || json.Unmarshal(envelope.Payload, &request) != nil || request.Operation.IsZero() || request.Installation.IsZero() ||
		!hmac.Equal([]byte(envelope.Permit), []byte(cleanupProof(key, request.Operation, request.Installation, "permit/"+string(envelope.HostKey)))) ||
		!validReceiptSignature(envelope.HostKey, envelope.Payload, envelope.Signature) {
		http.Error(w, "invalid receipt", http.StatusForbidden)
		return
	}
	store, ok := s.operations.(interface {
		CheckCleanupReceiptOperation(context.Context, util.UUID) error
		ReceiveCleanupReceipt(context.Context, provisioning.CleanupResult) error
	})
	if !ok {
		http.Error(w, "receipt unavailable", http.StatusConflict)
		return
	}
	ack := "ready"
	switch request.Purpose {
	case "probe":
		if store.CheckCleanupReceiptOperation(r.Context(), request.Operation) != nil {
			http.Error(w, "cleanup operation unavailable", http.StatusConflict)
			return
		}
	case "done":
		if _, err := request.StageActions(); err != nil {
			http.Error(w, "incomplete receipt", http.StatusBadRequest)
			return
		}
		if store.ReceiveCleanupReceipt(r.Context(), request.CleanupResult) != nil {
			http.Error(w, "receipt unavailable", http.StatusConflict)
			return
		}
		ack = "ack"
	default:
		http.Error(w, "unknown receipt purpose", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(cleanupProof(key, request.Operation, request.Installation, ack)))
}
