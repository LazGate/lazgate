package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/enrollment"
	"laz/internal/server/common/connections"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestUserDetailsSectionsAreScoped(t *testing.T) {
	st, err := store.OpenSQLite(t.TempDir() + "/main.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	user, err := st.CreateUser(model.User{Username: "test", DisplayName: "Test"})
	if err != nil {
		t.Fatal(err)
	}
	node, err := st.CreateNode(model.Node{Name: "Server", Type: model.NodeTypeNativeHy2, Region: "NL"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.CreateConnectionBundle(model.ConnectionBundle{Connection: model.Connection{UserID: user.ID, NodeID: node.ID, Name: "Phone", Protocol: model.ProtocolHysteria2}, Hysteria2Material: &model.Hysteria2ConnectionMaterial{Password: "secret", PasswordHash: "hash"}})
	if err != nil {
		t.Fatal(err)
	}
	app := &App{store: st}
	t.Run("compact user list", func(t *testing.T) {
		w := httptest.NewRecorder()
		app.usersHandler(w, httptest.NewRequest(http.MethodGet, "/api/v1/users?include=list", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		var payload struct {
			Items []map[string]json.RawMessage `json:"items"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.Items) != 1 || len(payload.Items[0]) != 9 {
			t.Fatalf("unexpected list fields: %s", w.Body.String())
		}
		for _, key := range []string{"id", "name", "access", "created_at", "connection_names", "connection_count", "traffic_today_bytes", "traffic_all_time_bytes"} {
			if payload.Items[0][key] == nil {
				t.Fatalf("missing %s", key)
			}
		}
	})
	for section, fields := range map[string][]string{
		"overview":    {"user", "online", "active_connections", "last_seen_ms", "totals"},
		"traffic":     {"traffic_over_time"},
		"connections": {"connections"},
	} {
		t.Run(section, func(t *testing.T) {
			w := httptest.NewRecorder()
			app.userSubroutes(w, httptest.NewRequest(http.MethodGet, "/api/v1/users/"+user.ID.String()+"/"+section, nil))
			if w.Code != http.StatusOK {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			var payload map[string]json.RawMessage
			if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if len(payload) != len(fields) {
				t.Fatalf("extra data: %s", w.Body.String())
			}
			for _, field := range fields {
				if payload[field] == nil {
					t.Fatalf("missing %s", field)
				}
			}
			if section == "connections" {
				var rows []map[string]json.RawMessage
				if err := json.Unmarshal(payload["connections"], &rows); err != nil {
					t.Fatal(err)
				}
				if len(rows) != 1 || len(rows[0]) != 8 {
					t.Fatalf("unexpected connection fields: %s", payload["connections"])
				}
				for _, key := range []string{"id", "name", "node_id", "node_name", "protocol", "access", "pending", "sessions"} {
					if rows[0][key] == nil {
						t.Fatalf("missing %s", key)
					}
				}
			}
		})
	}
}

type provisionRetryQueue struct {
	queue.NopStore
	attempts []util.UUID
}

func (q *provisionRetryQueue) EnqueueIfAbsent(_ context.Context, message queue.Message) error {
	q.attempts = append(q.attempts, message.ID)
	if len(q.attempts) == 2 {
		return errors.New("queue unavailable")
	}
	return nil
}

func TestProvisionAddsToOwnedConnectionGroup(t *testing.T) {
	st, err := store.OpenSQLite(t.TempDir() + "/main.db")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.WrapSecrets(st, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	owner, err := st.CreateUser(model.User{Username: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := st.CreateUser(model.User{Username: "other"})
	if err != nil {
		t.Fatal(err)
	}
	nodes := make([]model.Node, 2)
	for i, name := range []string{"First", "Second"} {
		nodes[i], err = st.CreateNode(model.Node{Name: name, Type: model.NodeTypeNativeHy2})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.CreateHysteria2NodeConfig(model.Hysteria2NodeConfig{NodeID: nodes[i].ID, EndpointHost: "vpn.example", EndpointPort: 443}); err != nil {
			t.Fatal(err)
		}
	}
	tag, err := st.CreatePolicyTag(model.PolicyTag{Slug: "two", Name: "Two", AllowedNodeIDs: []util.UUID{nodes[0].ID, nodes[1].ID}, ConnectionLimit: 2})
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range []model.User{owner, other} {
		if _, err := st.AssignPolicyTag(model.UserPolicyTag{UserID: user.ID, TagID: tag.ID}); err != nil {
			t.Fatal(err)
		}
	}
	service := connections.New(st, enrollment.Adapters(st, func() (string, error) { return "synthetic", nil }))
	transport := &provisionRetryQueue{}
	service.SetTransport(transport)
	app := &App{store: st, connections: service}
	provision := func(user, node util.UUID, group util.UUID, name string) *httptest.ResponseRecorder {
		body, err := json.Marshal(map[string]any{"user_id": user, "node_id": node, "group_id": group, "name": name, "protocol": model.ProtocolHysteria2})
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		app.provisionAccess(w, httptest.NewRequest(http.MethodPost, "/api/v1/connections/provision", bytes.NewReader(body)))
		return w
	}
	if w := provision(owner.ID, nodes[0].ID, util.UUID{}, " Phone "); w.Code != http.StatusCreated {
		t.Fatalf("first server: %d %s", w.Code, w.Body)
	}
	groups, err := st.ConnectionGroups(owner.ID)
	if err != nil || len(groups) != 1 || len(groups[0].ConnectionIDs) != 1 || groups[0].Name != "Phone" {
		t.Fatalf("initial group: %+v %v", groups, err)
	}
	group := groups[0]
	token, err := st.ConnectionGroupToken(group.ID)
	if err != nil {
		t.Fatal(err)
	}
	if w := provision(other.ID, nodes[1].ID, group.ID, ""); w.Code != http.StatusNotFound {
		t.Fatalf("foreign group: %d %s", w.Code, w.Body)
	}
	if w := provision(owner.ID, nodes[1].ID, group.ID, ""); w.Code != http.StatusBadGateway {
		t.Fatalf("expected queue error while adding second server: %d %s", w.Code, w.Body)
	}
	saved, err := st.GroupConnectionIDs(owner.ID, group.ID)
	if err != nil || len(saved) != 2 || len(transport.attempts) != 2 {
		t.Fatalf("server should be saved at full quota before retry: %v %v", saved, err)
	}
	if w := provision(owner.ID, nodes[1].ID, util.UUID{}, "Different"); w.Code != http.StatusBadRequest {
		t.Fatalf("new connection must still obey the limit: %d %s", w.Code, w.Body)
	}
	if w := provision(owner.ID, nodes[1].ID, group.ID, ""); w.Code != http.StatusOK {
		t.Fatalf("retry at full quota: %d %s", w.Code, w.Body)
	}
	if len(transport.attempts) != 3 || transport.attempts[1] != transport.attempts[2] {
		t.Fatalf("retry must restore the same queue message: %v", transport.attempts)
	}
	if w := provision(owner.ID, nodes[1].ID, util.UUID{}, " Phone "); w.Code != http.StatusOK {
		t.Fatalf("retry by normalized name at full quota: %d %s", w.Code, w.Body)
	}
	if len(transport.attempts) != 4 || transport.attempts[2] != transport.attempts[3] {
		t.Fatalf("retry by name must restore the same queue message: %v", transport.attempts)
	}
	groups, err = st.ConnectionGroups(owner.ID)
	if err != nil || len(groups) != 1 || groups[0].ID != group.ID || groups[0].Name != group.Name ||
		len(groups[0].ConnectionIDs) != 2 || !slices.Equal(groups[0].ConnectionIDs, saved) {
		t.Fatalf("updated group: %+v %v", groups, err)
	}
	if got, err := st.ConnectionGroupToken(group.ID); err != nil || got != token {
		t.Fatal("group subscription changed", err)
	}
}
