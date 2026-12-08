package web

import (
	"context"
	"github.com/go-chi/chi/v5"
	hyconfig "laz/internal/common/protocol/hysteria/config"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	admin "laz/internal/server/admin"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
	transport "laz/internal/server/storage/transport"
	"path/filepath"

	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInstallationInputSecretsAreRedactedAndRetained(t *testing.T) {
	var previous, current map[string]any
	json.Unmarshal([]byte(`{"obfs":{"password":"fixture-password"},"outbounds":[{"password":"fixture-outbound","name":"proxy"}],"token":"fixture-token"}`), &previous)
	encoded, _ := json.Marshal(previous)
	json.Unmarshal(encoded, &current)
	publicInstallationInput(current)
	public, _ := json.Marshal(current)
	if strings.Contains(string(public), "fixture-") {
		t.Fatal("secret exposed")
	}
	restored, _ := json.Marshal(retainInputSecrets(previous, current))
	if string(restored) != string(encoded) {
		t.Fatalf("secrets not retained: %s", restored)
	}
}

func TestInstallationInputRequiresWritePermission(t *testing.T) {
	for _, method := range []string{"GET", "PUT"} {
		w := httptest.NewRecorder()
		(&App{}).installationInput(w, httptest.NewRequest(method, "/nodes/installations/unknown", nil))
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
}

func TestRegisteredStoppedInstallationOpensInputEditor(t *testing.T) {
	ctx := context.Background()
	raw, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "operations.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := transport.New(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	node := model.Node{ID: util.New(), Name: "registered", Status: model.StatusActive}
	op := operations.Operation{ID: util.New(), NodeID: node.ID, Kind: "hysteria2.reinstall", Initiator: util.New()}
	p := operations.Reinstallation{OperationID: op.ID, NodeID: node.ID, ReplacementID: util.New(), Kind: "hysteria2.install", Inner: queue.Message{ID: util.New(), Type: "hysteria.install.dns", Payload: []byte(`{"state":{"input":{"node_name":"registered","ssh_host":"192.0.2.1","ssh_port":22}}}`)}}
	m := p.Message(operations.ReinstallPrefix + p.Inner.Type)
	if err = st.StartOperation(ctx, op, "node:"+node.ID.String(), m); err != nil {
		t.Fatal(err)
	}
	if err = st.Complete(ctx, m, operations.Result{Status: queue.StatusFailed, KeepOperationLock: true}); err != nil {
		t.Fatal(err)
	}
	a := &App{store: &reinstallationAdmissionStore{node: node}, operations: st}
	r := httptest.NewRequest("GET", "/nodes/installations/"+op.ID.String(), nil)
	route := chi.NewRouteContext()
	route.URLParams.Add("id", op.ID.String())
	ctx = context.WithValue(ctx, chi.RouteCtxKey, route)
	ctx = admin.WithPrincipal(ctx, admin.Principal{IdentityID: util.New(), Permissions: []admin.Permission{admin.PermissionNodesWrite}})
	w := httptest.NewRecorder()
	a.installationInput(w, r.WithContext(ctx))
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "registered") {
		t.Fatal("missing editable input")
	}
}

type recoveryParentStore struct {
	Store
	node   util.UUID
	called bool
}

func (s *recoveryParentStore) NodeDDNSPlan(_ context.Context, node util.UUID) (*ddns.Plan, error) {
	s.called = true
	s.node = node
	return nil, ddns.ErrNotFound
}
func TestReinstallationDNSRecoveryReachesParentPlan(t *testing.T) {
	ctx := context.Background()
	raw, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "operations.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := transport.New(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"hysteria2.reinstall", "amneziawg.reinstall", "masque.reinstall"} {
		op := operations.Operation{ID: util.New(), NodeID: util.New(), Kind: kind, Initiator: util.New()}
		m := operations.Reinstallation{OperationID: op.ID, NodeID: op.NodeID, ReplacementID: util.New(), Inner: queue.Message{ID: util.New(), Type: "hysteria.install.dns", Payload: []byte(`{}`)}}.Message(operations.ReinstallPrefix + "hysteria.install.dns")
		if err = st.StartOperation(ctx, op, "node:"+op.NodeID.String(), m); err != nil {
			t.Fatal(err)
		}
		if err = st.Complete(ctx, m, operations.Result{Status: queue.StatusFailed, KeepOperationLock: true}); err != nil {
			t.Fatal(err)
		}
		store := &recoveryParentStore{}
		a := &App{store: store, operations: st}
		r := httptest.NewRequest("GET", "/nodes/operations/"+op.ID.String()+"/dns-plan", nil)
		route := chi.NewRouteContext()
		route.URLParams.Add("id", op.ID.String())
		requestCtx := context.WithValue(ctx, chi.RouteCtxKey, route)
		requestCtx = admin.WithPrincipal(requestCtx, admin.Principal{IdentityID: util.New(), Permissions: []admin.Permission{admin.PermissionNodesWrite}})
		w := httptest.NewRecorder()
		a.installationDNSPlan(w, r.WithContext(requestCtx))
		if !store.called || store.node != op.NodeID {
			t.Fatal(kind, w.Code, w.Body.String())
		}
	}
}

func TestInstallationInputValidatesISORegion(t *testing.T) {
	input := map[string]any{"node_name": "Test", "ssh_host": "192.0.2.1", "ssh_port": 22, "outgoing_ipv6": "auto", "settings": hyconfig.Defaults()}
	for _, region := range []string{"", "GB", "AX", "ru", "SU", "DD", "TP", "UK", "ZZ"} {
		input["region"] = region
		err := validateInstallationInput("hysteria2.install", input)
		want := region == "" || region == "GB" || region == "AX" || region == "ru"
		if (err == nil) != want {
			t.Errorf("region %q: expected valid=%t, got %v", region, want, err)
		}
	}
}
