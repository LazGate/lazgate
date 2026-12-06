package web

import (
	"bytes"
	"context"
	"encoding/json"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	admin "laz/internal/server/admin"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
	"net/http/httptest"
	"testing"
)

func TestAddressContinuationEditsReservedOperation(t *testing.T) {
	for _, kind := range []string{"hysteria2.addresses.update", "amneziawg.addresses.update"} {
		ctx := context.Background()
		st := testOperationJournal(t)
		p := operations.SettingsUpdate{OperationID: util.New(), NodeID: util.New(), Network: &provisioning.NetworkSettings{DDNS: &ddns.Installation{IPMode: "v4", IPv4: "8.8.8.8"}}, AddressChange: &operations.AddressChange{Endpoint: "vpn.example", IPMode: "v4", IPv4: "8.8.8.8", Resolved: &ddns.Installation{IPv4: "8.8.8.8"}}}
		if kind == "hysteria2.addresses.update" {
			p.Hysteria = &model.Hysteria2NodeConfig{EndpointPort: 443}
		} else {
			p.Amnezia = &model.AmneziaWGNodeConfig{ListenPort: 443}
		}
		m := p.Message(operations.SettingsNetwork)
		if err := st.StartOperation(ctx, operations.Operation{ID: p.OperationID, NodeID: p.NodeID, Kind: kind, Initiator: util.New()}, "node:"+p.NodeID.String(), m); err != nil {
			t.Fatal(err)
		}
		if err := st.Complete(ctx, m, operations.Result{Status: queue.StatusFailed, KeepOperationLock: true}); err != nil {
			t.Fatal(err)
		}
		op, _ := st.GetOperation(ctx, p.OperationID)
		// No node store or DNS provider: editing must use the existing checkpoint.
		a := &App{operations: st}
		path := "/nodes/" + p.NodeID.String() + "/addresses?continuation=" + op.ID.String()
		request := func(method, url, body string) *httptest.ResponseRecorder {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(method, url, bytes.NewBufferString(body))
			r = r.WithContext(admin.WithPrincipal(r.Context(), admin.Principal{IdentityID: util.New(), Permissions: []admin.Permission{admin.PermissionNodesWrite}}))
			a.nodeAddresses(w, r, p.NodeID)
			return w
		}
		w := request("GET", path, "")
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		var view struct {
			Attempt util.UUID `json:"attempt_id"`
			IP      string    `json:"input_ipv4"`
		}
		json.Unmarshal(w.Body.Bytes(), &view)
		if view.Attempt != op.AttemptID || view.IP != "8.8.8.8" {
			t.Fatal(view)
		}
		w = request("POST", path+"&attempt_id="+util.New().String(), `{"ipv4":"1.1.1.1","ipv6":""}`)
		if w.Code != 409 {
			t.Fatal("stale attempt", w.Code)
		}
		w = request("POST", path+"&attempt_id="+op.AttemptID.String(), `{"ipv4":"1.1.1.1","ipv6":""}`)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		_, saved, err := st.InstallationInput(ctx, op.ID)
		if err != nil {
			t.Fatal(err)
		}
		var got operations.SettingsUpdate
		json.Unmarshal(saved.Payload, &got)
		if got.AddressChange.IPv4 != "1.1.1.1" || got.AddressChange.Resolved != nil || got.Network.DDNS.IPv4 != "1.1.1.1" {
			t.Fatal("edited address lost")
		}
		all, err := st.ListOperations(ctx, p.NodeID)
		if err != nil || len(all) != 1 || all[0].ID != op.ID || all[0].State != "failed" {
			t.Fatal("edit launched a new operation", err)
		}
	}
}
