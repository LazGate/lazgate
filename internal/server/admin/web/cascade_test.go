package web

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"laz/internal/common/util"
	"laz/internal/server/admin"
	domain "laz/internal/server/agent/common/cascade"
	"net/http/httptest"
	"strings"
	"testing"

	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestCascadeEntityRoutes(t *testing.T) {
	st, err := store.OpenSQLite(t.TempDir() + "/main.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	source, err := st.CreateNode(model.Node{Name: "entry", Type: model.NodeTypeNativeMasque})
	if err != nil {
		t.Fatal(err)
	}
	exit, err := st.CreateNode(model.Node{Name: "exit", Type: model.NodeTypeNativeAmneziaWG})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []model.Node{source, exit} {
		if err = st.SaveCascadeHost(context.Background(), n.ID, util.New(), "012345678901234567890123456789ab"); err != nil {
			t.Fatal(err)
		}
	}
	state, err := st.CascadeState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	plan, err := state.Attach(source.ID, exit.ID, domain.Policy{Default: domain.Tunnel}, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan.Membership.ID = util.New()
	plan.Membership.Name = "Named cascade"
	if err = st.PublishCascade(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
	a := &App{store: st, operations: testOperationJournal(t), webPrefix: "/admin"}
	router := chi.NewRouter()
	router.Get("/cascades", a.cascades)
	router.Get("/cascades/{id}", a.cascades)
	router.Post("/cascades/{id}", a.cascades)
	request := func(method, path string, body any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, operationTestRequest(httptest.NewRequest(method, path, bytes.NewReader(raw))))
		return w
	}
	for _, path := range []string{"/cascades", "/cascades/" + plan.Membership.ID.String()} {
		r := request("GET", path, nil)
		if r.Code != 200 || !strings.Contains(r.Body.String(), "Named cascade") {
			t.Fatal(r.Code, r.Body.String())
		}
		for _, secret := range []string{"snapshot", "private_key", "password"} {
			if strings.Contains(r.Body.String(), secret) {
				t.Fatal("private operation data exposed", secret)
			}
		}
	}
	r := request("POST", "/cascades/"+plan.Membership.ID.String(), map[string]any{"action": "apply", "name": "Renamed", "node_id": source.ID, "exit_node_id": exit.ID, "policy": domain.Policy{Default: domain.Direct}})
	if r.Code != 202 {
		t.Fatal(r.Code, r.Body.String())
	}
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		if got := a.permissionForRequest(httptest.NewRequest(method, "/admin/api/v1/cascades", nil)); got != admin.PermissionNodesWrite {
			t.Fatal("incorrect permission", got)
		}
	}
	for _, path := range []string{"/admin/cascades", "/admin/cascades/new", "/admin/cascades/" + plan.Membership.ID.String(), "/admin/cascades/" + plan.Membership.ID.String() + "/edit"} {
		w := httptest.NewRecorder()
		a.webIndex(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 {
			t.Fatal("deep page unavailable", path, w.Code)
		}
	}
}

func TestCascadeAPIQueuesAndLocksBothServers(t *testing.T) {
	st, err := store.OpenSQLite(t.TempDir() + "/main.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	aNode, err := st.CreateNode(model.Node{Name: "source", Type: model.NodeTypeNativeMasque})
	if err != nil {
		t.Fatal(err)
	}
	bNode, err := st.CreateNode(model.Node{Name: "exit", Type: model.NodeTypeNativeAmneziaWG})
	if err != nil {
		t.Fatal(err)
	}
	cNode, err := st.CreateNode(model.Node{Name: "independent-source", Type: model.NodeTypeNativeMasque})
	if err != nil {
		t.Fatal(err)
	}
	dNode, err := st.CreateNode(model.Node{Name: "independent-exit", Type: model.NodeTypeNativeAmneziaWG})
	if err != nil {
		t.Fatal(err)
	}
	a := &App{store: st, operations: testOperationJournal(t)}
	request := func(method string, body any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		a.cascade(w, operationTestRequest(httptest.NewRequest(method, "/", bytes.NewReader(raw))), aNode.ID, util.New())
		return w
	}
	input := map[string]any{"action": "apply", "exit_node_id": bNode.ID, "policy": map[string]any{"default": "tunnel", "rules": []any{map[string]any{"kind": "domain", "values": []string{"example.com"}, "action": "direct"}}}}
	if r := request("POST", input); r.Code != 400 {
		t.Fatal(r.Code, r.Body.String())
	}
	input["name"] = "Test cascade"
	input["policy"] = map[string]any{"default": "tunnel", "rules": []any{}}
	if r := request("POST", input); r.Code != 202 {
		t.Fatal(r.Code, r.Body.String())
	}
	op, err := a.operations.ActiveOperation(context.Background(), bNode.ID)
	if err != nil || op.NodeID != aNode.ID {
		t.Fatal("exit is not reserved", op, err)
	}
	if r := request("POST", input); r.Code != 409 {
		t.Fatal("concurrent operation accepted", r.Code, r.Body.String())
	}
	if r := request("GET", nil); r.Code != 200 || !strings.Contains(r.Body.String(), `"operation"`) || strings.Contains(r.Body.String(), `"snapshot"`) {
		t.Fatal(r.Code, r.Body.String())
	}
	// An unrelated pair must remain available while the first cascade is queued.
	input["exit_node_id"] = dNode.ID
	raw, _ := json.Marshal(input)
	w := httptest.NewRecorder()
	a.cascade(w, operationTestRequest(httptest.NewRequest("POST", "/", bytes.NewReader(raw))), cNode.ID, util.New())
	if w.Code != 202 {
		t.Fatal("independent cascade blocked", w.Code, w.Body.String())
	}
}

func TestCascadeMaintenanceActionsUseOperationJournal(t *testing.T) {
	st, err := store.OpenSQLite(t.TempDir() + "/main.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	makeNode := func(name string, kind model.NodeType, verified bool) model.Node {
		n, e := st.CreateNode(model.Node{Name: name, Type: kind})
		if e != nil {
			t.Fatal(e)
		}
		if verified {
			if e = st.SaveCascadeHost(ctx, n.ID, util.New(), "012345678901234567890123456789ab"); e != nil {
				t.Fatal(e)
			}
		}
		if e = st.TransitionNodeStatus(n.ID, model.StatusActive, model.StatusMaintenance); e != nil {
			t.Fatal(e)
		}
		return n
	}
	aNode := makeNode("entry", model.NodeTypeNativeHy2, true)
	bNode := makeNode("exit", model.NodeTypeNativeHy2, true)
	cNode := makeNode("unverified-offline-exit", model.NodeTypeNativeHy2, false)
	state, err := st.CascadeState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := state.Attach(aNode.ID, bNode.ID, domain.Policy{Default: domain.Tunnel}, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan.Membership.ID = util.New()
	plan.Membership.Name = "Offline cascade"
	if err = st.PublishCascade(ctx, plan); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"rotate", "detach", "apply"} {
		t.Run(action, func(t *testing.T) {
			app := &App{store: st, operations: testOperationJournal(t)}
			input := map[string]any{"action": action, "name": "Updated", "exit_node_id": cNode.ID, "policy": domain.Policy{Default: domain.Direct}}
			raw, _ := json.Marshal(input)
			w := httptest.NewRecorder()
			app.cascade(w, operationTestRequest(httptest.NewRequest("POST", "/", bytes.NewReader(raw))), aNode.ID, plan.Membership.ID)
			if w.Code != 202 || !strings.Contains(w.Body.String(), "operation_id") {
				t.Fatal(w.Code, w.Body.String())
			}
			op, e := app.operations.ActiveOperation(ctx, aNode.ID)
			if e != nil || op.Kind != "cascade.update" {
				t.Fatal(op, e)
			}
		})
	}
}
