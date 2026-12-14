package web

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/go-chi/chi/v5"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	storage "laz/internal/server/storage"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGroupSubscriptionAccess(t *testing.T) {
	raw, err := storage.OpenSQLite(t.TempDir() + "/group.db")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := storage.WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	user, err := st.CreateUser(model.User{Username: "group-test"})
	if err != nil {
		t.Fatal(err)
	}
	add := func(i int, groupID util.UUID) model.ConnectionBundle {
		node, e := st.CreateNode(model.Node{Name: fmt.Sprintf("Main%d", i), Type: model.NodeTypeNativeHy2})
		if e != nil {
			t.Fatal(e)
		}
		if _, e = st.CreateHysteria2NodeConfig(model.Hysteria2NodeConfig{NodeID: node.ID, EndpointHost: "vpn.example", EndpointPort: 443}); e != nil {
			t.Fatal(e)
		}
		bundle, e := st.CreateConnectionBundle(model.ConnectionBundle{GroupID: groupID, Connection: model.Connection{UserID: user.ID, NodeID: node.ID, Protocol: model.ProtocolHysteria2, Name: "Phone"}, Hysteria2Material: &model.Hysteria2ConnectionMaterial{Password: "secret", PasswordHash: "hash"}})
		if e != nil {
			t.Fatal(e)
		}
		return bundle
	}
	first := add(0, util.UUID{})
	token, err := st.ConnectionGroupToken(first.GroupID)
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	New(Config{Store: st}).Mount(router)
	request := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	code, err := st.SubscriptionCode(token)
	if err != nil {
		t.Fatal(err)
	}
	happ := "/s/1a1" + code + "/all"
	for _, invalid := range []string{"/s/1a0" + code + "/all", "/s/1a1" + token.String() + "/all"} {
		if request(invalid).Code == 200 {
			t.Fatal("invalid group link accepted")
		}
	}
	if request("/s/1c3"+code+"/all?overwrite=false").Code != 200 {
		t.Fatal("mixed Clash Mi subscription failed")
	}
	w := request(happ)
	if w.Code != 200 || !strings.Contains(w.Body.String(), first.Connection.ID.String()) || len(strings.Fields(w.Body.String())) != 1 {
		t.Fatal("single-member group export failed", w.Code)
	}
	second := add(1, first.GroupID)
	w = request(happ)
	if w.Code != 200 || strings.Count(w.Body.String(), "hysteria2://")+strings.Count(w.Body.String(), "hy2://") != 2 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("group export failed", w.Code, w.Body.String())
	}
	w = request("/s/1d1" + code + "/blocked-tg")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var config struct {
		Route struct {
			RuleSet []struct {
				URL string `json:"url"`
			} `json:"rule_set"`
		} `json:"route"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &config); err != nil {
		t.Fatal(err)
	}
	if len(config.Route.RuleSet) == 0 {
		t.Fatal("rules missing")
	}
	ruleURL := config.Route.RuleSet[0].URL
	encoded := hex.EncodeToString([]byte(code))
	if !strings.Contains(ruleURL, "/s/1d1"+encoded+"/") {
		t.Fatal("subscription did not return short rule URL")
	}
	if strings.Contains(ruleURL, "client=") || request(ruleURL+"&client=other").Code != 200 {
		t.Fatal("unexpected client dependence in group rules")
	}
	if w = request(ruleURL); w.Code != 200 {
		t.Fatal("remote group rules unavailable", w.Code, w.Body.String())
	}
	if _, err = st.UpdateConnectionDesiredStatus(first.Connection.ID, model.ConnectionStatusDeleted); err != nil {
		t.Fatal(err)
	}
	w = request(happ)
	if w.Code != 200 || strings.Contains(w.Body.String(), first.Connection.ID.String()) || !strings.Contains(w.Body.String(), second.Connection.ID.String()) {
		t.Fatal("deleted credentials exported")
	}
	if _, err = st.UpdateUserStatus(user.ID, model.UserStatusHeld); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{happ, ruleURL} {
		if w = request(path); w.Code == 200 {
			t.Fatal("blocked user has access")
		}
	}
}
