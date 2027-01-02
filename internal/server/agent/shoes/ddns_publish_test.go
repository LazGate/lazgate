package shoes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/common/ddns"
	store "laz/internal/server/storage"
)

type fixtureDNSRecord struct {
	ID               int
	Name, Type, Data string
}

type fixtureDNS struct {
	records               []fixtureDNSRecord
	limited, loseResponse bool
	writes                int
}

// Stop at the HTTP boundary. Even a malformed request cannot leave this process.
func (d *fixtureDNS) RoundTrip(req *http.Request) (*http.Response, error) {
	const path = "/api/v2/zones/123/records"
	if req.URL.Host != "dynv6.com" || req.URL.Scheme != "https" || req.Header.Get("Authorization") != "Bearer fixture-token" {
		return nil, errors.New("unexpected DDNS destination or credential")
	}
	resp := &http.Response{StatusCode: 200, Header: make(http.Header), Body: http.NoBody, Request: req}
	switch {
	case req.Method == "GET" && req.URL.Path == path:
		if d.limited {
			d.limited = false
			resp.StatusCode = 429
			resp.Header.Set("Retry-After", "45")
			return resp, nil
		}
		b, err := json.Marshal(d.records)
		if err != nil {
			return nil, err
		}
		resp.Body = io.NopCloser(strings.NewReader(string(b)))
		return resp, nil
	case req.Method == "POST" && req.URL.Path == path:
		var row fixtureDNSRecord
		if err := json.NewDecoder(req.Body).Decode(&row); err != nil {
			return nil, err
		}
		row.ID = len(d.records) + 1
		d.records = append(d.records, row)
	case req.Method == "PATCH" && req.URL.Path == path+"/1":
		var patch struct{ Data string }
		if err := json.NewDecoder(req.Body).Decode(&patch); err != nil {
			return nil, err
		}
		d.records[0].Data = patch.Data
	default:
		return nil, fmt.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
	}
	d.writes++
	if d.loseResponse {
		d.loseResponse = false
		return nil, io.ErrUnexpectedEOF
	}
	return resp, nil
}

func TestShoesDDNSPublishRecovery(t *testing.T) {
	if os.Getenv("SHOES_TEST_PROVIDER") != "local" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestShoesDDNSPublishRecovery$")
		cmd.Env = append(os.Environ(), "SHOES_TEST_PROVIDER=local")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return
	}
	provider := &fixtureDNS{records: []fixtureDNSRecord{{1, "node", "A", "8.8.4.4"}, {2, "node", "TXT", "retain"}}}
	http.DefaultTransport = provider
	ctx := ddns.WithOperation(context.Background(), util.New())
	path := filepath.Join(t.TempDir(), "panel.db")
	open := func() (*store.SecureStore, func()) {
		db, err := store.OpenSQLite(path)
		if err != nil {
			t.Fatal(err)
		}
		st, err := store.WrapSecrets(db, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
		if err != nil {
			db.Close()
			t.Fatal(err)
		}
		return st, func() { db.Close() }
	}
	st, closeDB := open()
	defer func() { closeDB() }()
	entry := ddns.Entry{ID: util.New(), Name: "fixture", Provider: ddns.Dynv6, Domain: "example.org", ZoneID: "123", Token: "fixture-token"}
	if err := st.SaveDDNS(ctx, entry, true); err != nil {
		t.Fatal(err)
	}
	service := ddns.New(st)
	in := &ddns.Installation{EntryID: entry.ID, Subdomain: "node", IPMode: "dual", IPv4: "8.8.8.8", IPv6: "2001:4860::1"}
	plan, err := service.InstallationPreview(ctx, in)
	if err != nil || len(plan.Actions) != 2 || provider.writes != 0 {
		t.Fatal("preview", err, len(plan.Actions))
	}
	in.PlanID = plan.ID
	if service.AcceptPreview(ctx, in, "") == nil {
		t.Fatal("accepted without adoption")
	}
	in.AdoptExisting = true
	provider.records[0].Data = "8.8.4.3"
	if err := service.AcceptPreview(ctx, in, ""); !errors.Is(err, ddns.ErrPlanChanged) {
		t.Fatal("stale plan", err)
	}
	provider.records[0].Data = "8.8.4.4"
	if err := service.AcceptPreview(ctx, in, ""); err != nil {
		t.Fatal(err)
	}
	state := installState{NodeID: util.New(), Input: InstallRequest{PublicDomain: "node.example.org", DDNS: in}}
	job := state.message("shoes.install.dns")
	if strings.Contains(string(job.Payload), "fixture-token") {
		t.Fatal("credential in outbox")
	}
	provider.limited = true
	start := time.Now()
	result, err := NewInstaller(st).Handle(ctx, job)
	if err == nil || result.RetryAt.Before(start.Add(44*time.Second)) || provider.writes != 0 || len(result.Next) != 0 {
		t.Fatal("retry after", result.Status, err)
	}
	provider.loseResponse = true
	result, err = NewInstaller(st).Handle(ctx, job)
	if result.Status != queue.StatusFailed || provider.writes != 1 || len(result.Next) != 0 {
		t.Fatal("lost response", result.Status, err, result.PublicReason)
	}
	closeDB()
	st, closeDB = open()
	for range 2 {
		result, err = NewInstaller(st).Handle(ctx, job)
		if err != nil || result.Status != queue.StatusApplied || len(result.Next) != 1 || result.Next[0].Type != "shoes.install.binary" {
			t.Fatal("restart or duplicate", result.Status, err, result.PublicReason)
		}
	}
	if provider.writes != 2 || len(provider.records) != 3 || provider.records[0].Data != in.IPv4 || provider.records[1].Data != "retain" || provider.records[2].Data != in.IPv6 {
		t.Fatal("unexpected record mutation", provider)
	}
	service = ddns.New(st)
	if _, err := service.InstallationPreview(ctx, in); !errors.Is(err, ddns.ErrInstallationNameReserved) {
		t.Fatal("reserved host", err)
	}
	actual, err := service.Current(ctx, state.NodeID, state.Input.PublicDomain)
	if err != nil || actual == nil || actual.IPv4 != in.IPv4 || actual.IPv6 != in.IPv6 {
		t.Fatal("stored addresses", err)
	}

	// An explicit edit preview must not treat the same node as a second installation.
	updated := *actual
	updated.IPv4 = "1.1.1.1"
	edit, e := service.Preview(ctx, &updated)
	if e != nil {
		t.Fatal(e)
	}
	updated.PlanID, updated.AdoptExisting = edit.ID, true
	if err := service.AcceptEditPreview(ctx, &updated, util.New()); !errors.Is(err, ddns.ErrInstallationNameReserved) {
		t.Fatal("other owner", err)
	}
	if err := service.AcceptPreview(ctx, &updated, ""); !errors.Is(err, ddns.ErrInstallationNameReserved) {
		t.Fatal("second installation", err)
	}
	if err := service.AcceptEditPreview(ctx, &updated, state.NodeID); err != nil {
		t.Fatal("preview for existing owner", err)
	}
	if err := service.Reconcile(ctx, state.NodeID, &updated, actual); err != nil {
		t.Fatal(err)
	}
	if provider.writes != 3 || provider.records[0].Data != updated.IPv4 || provider.records[1].Data != "retain" || provider.records[2].Data != actual.IPv6 {
		t.Fatal("edit changed unrelated records")
	}
}
