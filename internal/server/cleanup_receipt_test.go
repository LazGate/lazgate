package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
)

type callbackJournal struct {
	operations.OperationJournal
	operation, installation util.UUID
}

func (j *callbackJournal) CheckCleanupReceiptOperation(context.Context, util.UUID) error { return nil }

func (j *callbackJournal) ReceiveCleanupReceipt(_ context.Context, receipt provisioning.CleanupResult) error {
	j.operation, j.installation = receipt.Operation, receipt.Installation
	return nil
}
func TestCleanupProofOnlyAcknowledgesItsOperationAndInstallation(t *testing.T) {
	key := strings.Repeat("ab", 32)
	journal := new(callbackJournal)
	server := Server{secretKey: key, operations: journal}
	op, installation := util.New(), util.New()
	path := filepath.Join(t.TempDir(), "host")
	if output, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", path).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, output)
	}
	pub, err := os.ReadFile(path + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	host, err := provisioning.ParseSSHHostKey(string(pub))
	if err != nil {
		t.Fatal(err)
	}
	delivery := receiptDelivery("https://panel.test", key)(op, installation, host)
	result := provisioning.CleanupResult{Operation: op, Installation: installation}
	post := func(purpose string, tamper bool) *httptest.ResponseRecorder {
		payload, err := json.Marshal(struct {
			provisioning.CleanupResult
			Purpose string `json:"purpose"`
		}{result, purpose})
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("ssh-keygen", "-Y", "sign", "-n", "lazgate-cleanup-receipt", "-f", path)
		cmd.Stdin = bytes.NewReader(payload)
		sig, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		if tamper {
			payload = bytes.Replace(payload, []byte("probe"), []byte("done"), 1)
		}
		raw, _ := json.Marshal(map[string]any{"payload": json.RawMessage(payload), "signature": string(sig), "permit": delivery.Permit, "host_key": host})
		response := httptest.NewRecorder()
		server.receiveCleanupReceipt(response, httptest.NewRequest("POST", cleanupReceiptPath, bytes.NewReader(raw)))
		return response
	}
	if r := post("probe", false); r.Code != 200 || fmt.Sprintf("%x", sha256.Sum256(r.Body.Bytes())) != delivery.ProbeHash || !journal.operation.IsZero() {
		t.Fatal("probe failed", r)
	}
	if r := post("probe", true); r.Code != 403 {
		t.Fatal("probe signature reused for completion")
	}
	for _, name := range []string{"resources", "shared", "account"} {
		if r := post("done", false); r.Code != 400 || !journal.operation.IsZero() {
			t.Fatal("incomplete receipt accepted")
		}
		result.Checkpoints = append(result.Checkpoints, provisioning.CleanupCheckpoint{ID: util.New(), Name: name, Started: 1, Finished: 2})
	}
	result.Installation = util.New()
	if r := post("done", false); r.Code != 403 {
		t.Fatal("cross-installation receipt accepted")
	}
	result.Installation = installation
	if r := post("done", false); r.Code != 200 || journal.operation != op || fmt.Sprintf("%x", sha256.Sum256(r.Body.Bytes())) != delivery.AckHash {
		t.Fatal("missing bound acknowledgement", r)
	}
}
