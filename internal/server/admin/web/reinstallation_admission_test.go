package web

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	admin "laz/internal/server/admin"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
	transport "laz/internal/server/storage/transport"
)

type reinstallationAdmissionStore struct {
	Store
	node    model.Node
	missing bool
}

func (s *reinstallationAdmissionStore) GetNode(util.UUID) (model.Node, error) {
	if s.missing {
		return model.Node{}, storageerrors.ErrNotFound
	}
	return s.node, nil
}
func (s *reinstallationAdmissionStore) ListNodes() []model.Node { return []model.Node{s.node} }
func (s *reinstallationAdmissionStore) TransitionNodeStatus(_ util.UUID, from, to model.Status) error {
	if s.node.Status != from {
		return errors.New("status changed")
	}
	s.node.Status = to
	return nil
}

func reinstallationRequest(a *App, id util.UUID) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/nodes/operations/"+id.String()+"/reinstall", nil)
	route := chi.NewRouteContext()
	route.URLParams.Add("id", id.String())
	ctx := context.WithValue(r.Context(), chi.RouteCtxKey, route)
	ctx = admin.WithPrincipal(ctx, admin.Principal{IdentityID: util.New(), Permissions: []admin.Permission{admin.PermissionNodesWrite}})
	w := httptest.NewRecorder()
	a.reinstallOperation(w, r.WithContext(ctx))
	return w
}

func TestMaintenanceRejectsReinstallationBeforeTransferAndAllowsResume(t *testing.T) {
	ctx := context.Background()
	raw, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "operations.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	journal, err := transport.New(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	node := model.Node{ID: util.New(), Name: "vpn", Status: model.StatusMaintenance}
	op := operations.Operation{ID: util.New(), NodeID: node.ID, Kind: "hysteria2.install", Initiator: util.New()}
	m := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: "hysteria.install.write_config", Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now(), Payload: []byte(`{"state":{"installation_id":"` + util.New().String() + `","input":{}}}`)}
	if err = journal.StartOperation(ctx, op, "node:"+node.ID.String(), m); err != nil {
		t.Fatal(err)
	}
	if err = journal.Complete(ctx, m, operations.Result{Status: queue.StatusApplied}); err != nil {
		t.Fatal(err)
	}
	before, err := journal.GetOperation(ctx, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	store := &reinstallationAdmissionStore{node: node}
	lifecycle := &operations.Lifecycle{Store: store, Journal: journal, Load: func(context.Context, util.UUID) (operations.SettingsUpdate, error) {
		return operations.SettingsUpdate{}, nil
	}, Disconnect: func(util.UUID) {}}
	a := &App{store: store, operations: journal, lifecycle: lifecycle}
	response := reinstallationRequest(a, op.ID)
	if response.Code != 409 {
		t.Fatal(response.Code, response.Body.String())
	}
	after, err := journal.GetOperation(ctx, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.State != before.State || after.CurrentStep != before.CurrentStep || !after.CleanupOperationID.IsZero() || after.AttemptID != before.AttemptID {
		t.Fatal("source operation changed", after)
	}
	// The rejected request must neither enqueue another operation nor invalidate
	// the source checkpoint. In particular node.resume must still acquire the node.
	var count, version int
	if err = raw.DB().QueryRow("select count(*) from server_operations").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if err = raw.DB().QueryRow("select version from server_operation_checkpoints where operation_id=?", op.ID.Bytes()).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if count != 1 || version != 1 {
		t.Fatal(count, version)
	}
	if _, err = lifecycle.Resume(ctx, node.ID, util.New(), "8.8.8.8"); err != nil {
		t.Fatal("maintenance exit blocked", err)
	}
	if store.node.Status != model.StatusResuming {
		t.Fatal(store.node.Status)
	}
}

type admissionJournal struct {
	operations.OperationJournal
	op     operations.Operation
	called bool
}

func (s *admissionJournal) GetOperation(context.Context, util.UUID) (operations.Operation, error) {
	return s.op, nil
}
func (s *admissionJournal) StartReinstallation(context.Context, util.UUID, util.UUID, util.UUID, operations.InstallationCleanupBuilder) error {
	s.called = true
	return errors.New("admitted fixture")
}
func TestReinstallationAdmissionAllowsActiveAndUnregisteredNodes(t *testing.T) {
	for _, tc := range []struct {
		name             string
		status           model.Status
		missing, allowed bool
	}{
		{"active", model.StatusActive, false, true}, {"reserved identity", "", true, true}, {"maintenance", model.StatusMaintenance, false, false}, {"resuming", model.StatusResuming, false, false}, {"deleted", model.StatusDeleted, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &reinstallationAdmissionStore{node: model.Node{ID: util.New(), Status: tc.status}, missing: tc.missing}
			journal := &admissionJournal{op: operations.Operation{ID: util.New(), NodeID: store.node.ID, Kind: "hysteria2.install"}}
			a := &App{store: store, operations: journal, lifecycle: &operations.Lifecycle{Store: store}}
			response := reinstallationRequest(a, journal.op.ID)
			if response.Code != 409 || journal.called != tc.allowed {
				t.Fatal(response.Code, journal.called, response.Body.String())
			}
		})
	}
}
