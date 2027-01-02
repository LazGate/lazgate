package web

import (
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"laz/internal/common/digest"
	"laz/internal/server/common/model"
	storage "laz/internal/server/storage"
)

type subscriptionStateStore struct {
	*storage.SecureStore
	mode string
}

func (s subscriptionStateStore) GetConnectionSubscriptionTokenByHash(hash digest.SHA256) (model.ConnectionSubscriptionToken, error) {
	record, err := s.SecureStore.GetConnectionSubscriptionTokenByHash(hash)
	switch s.mode {
	case "expired":
		record.ExpiresAt = time.Now().Add(-time.Minute)
	case "revoked":
		record.Status = model.StatusDeleted
	}
	return record, err
}

func TestRepresentationSubscriptionFreshnessAndAccess(t *testing.T) {
	for _, mode := range []string{"fresh", "shoes", "gecko", "expired", "revoked", "held-connection", "deleted-connection", "held-user", "deleted-user"} {
		t.Run(mode, func(t *testing.T) {
			raw, err := storage.OpenSQLite(t.TempDir() + "/test.db")
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			st, err := storage.WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
			if err != nil {
				t.Fatal(err)
			}
			user, err := st.CreateUser(model.User{Username: "subscription-test"})
			if err != nil {
				t.Fatal(err)
			}
			kind := model.NodeTypeNativeHy2
			obfs := "gecko"
			if mode == "shoes" {
				kind = model.NodeTypeNativeShoes
				obfs = "salamander"
			}
			node, err := st.CreateNode(model.Node{Name: "Test", Type: kind})
			if err != nil {
				t.Fatal(err)
			}
			config, err := st.CreateHysteria2NodeConfig(model.Hysteria2NodeConfig{NodeID: node.ID, EndpointHost: "old.example", EndpointPort: 443, ObfsEnabled: mode == "gecko" || mode == "shoes", ObfsType: obfs, ObfsPassword: "test-obfs"})
			if err != nil {
				t.Fatal(err)
			}
			bundle, err := st.CreateConnectionBundle(model.ConnectionBundle{Connection: model.Connection{UserID: user.ID, NodeID: node.ID, Protocol: model.ProtocolHysteria2, Name: "Phone"}, Hysteria2Material: &model.Hysteria2ConnectionMaterial{Password: "test-secret", PasswordHash: "test-hash"}})
			if err != nil {
				t.Fatal(err)
			}
			record, err := st.ReusableConnectionSubscriptionToken(bundle.Connection.ID, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			token := record.Token
			code, err := st.SubscriptionCode(token)
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasSuffix(mode, "connection") {
				status := model.ConnectionStatusHeld
				if mode == "deleted-connection" {
					status = model.ConnectionStatusDeleted
				}
				if _, err = st.UpdateConnectionDesiredStatus(bundle.Connection.ID, status); err != nil {
					t.Fatal(err)
				}
			}
			if strings.HasSuffix(mode, "user") {
				status := model.UserStatusHeld
				if mode == "deleted-user" {
					status = model.UserStatusDeleted
				}
				if _, err = st.UpdateUserStatus(user.ID, status); err != nil {
					t.Fatal(err)
				}
			}
			if mode != "fresh" && mode != "shoes" && mode != "gecko" {
				router := chi.NewRouter()
				New(Config{Store: subscriptionStateStore{st, mode}}).Mount(router)
				w := httptest.NewRecorder()
				path := "/s/1d0" + hex.EncodeToString([]byte(code)) + "/616c6c/lazgate-direct-000000.json?revision=old&index=0"
				router.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
				if w.Code != 403 {
					t.Fatalf("rule-set access bypass: %d", w.Code)
				}
			}
			for _, choice := range []string{"client=happ&representation=happ-subscription&profile=all", "client=clash-mi&representation=clash-mi-config&profile=all", "client=clash-mi&representation=clash-mi-config&profile=blocked-tg", "client=clash-mi&representation=clash-mi-config&profile=blocked-social-ai", "client=karing&representation=karing-config", "client=karing&representation=karing-config&profile=all", "client=karing&representation=karing-config&profile=blocked-tg", "client=karing&representation=karing-config&profile=blocked-social-ai", "client=hiddify&representation=hiddify-subscription", "client=sing-box&representation=sing-box-config&profile=all", "client=sing-box&representation=sing-box-config&profile=blocked-tg", "client=sing-box&representation=sing-box-config&profile=blocked-social-ai", "client=v2box&representation=v2box-config&profile=all", "client=v2box&representation=v2box-config&profile=blocked-tg", "client=v2box&representation=v2box-config&profile=blocked-social-ai"} {
				router := chi.NewRouter()
				New(Config{Store: subscriptionStateStore{st, mode}}).Mount(router)
				params, _ := url.ParseQuery(choice)
				slug := params.Get("profile")
				if slug == "" {
					slug = "all"
				}
				app := map[string]string{"happ": "a", "hiddify": "b", "clash-mi": "c", "karing": "d", "sing-box": "e", "v2box": "f"}[params.Get("client")]
				path := "/s/1" + app + "0" + code + "/" + slug
				request := func() *httptest.ResponseRecorder {
					w := httptest.NewRecorder()
					router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
					return w
				}
				w := request()
				if mode == "gecko" {
					if !strings.Contains(choice, "representation=hy2-uri") {
						if w.Code != http.StatusBadRequest {
							t.Fatalf("Happ compatibility status %d", w.Code)
						}
					} else if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "obfs=gecko") {
						t.Fatalf("Gecko URI status %d", w.Code)
					}
					continue
				}
				if mode != "fresh" && mode != "shoes" {
					if w.Code != http.StatusForbidden {
						t.Fatalf("access status %d", w.Code)
					}
					continue
				}
				if w.Code != 200 || !strings.Contains(w.Body.String(), "old.example") {
					t.Fatalf("initial export status %d", w.Code)
				}
				if strings.Contains(choice, "happ") && w.Header().Get("routing") == "" {
					t.Fatal("routing header missing")
				}
				if !strings.Contains(choice, "client=happ&") && w.Header().Get("routing") != "" {
					t.Fatal("Happ routing header leaked")
				}
				if w.Header().Get("Cache-Control") != "no-store" {
					t.Fatal("subscription cached")
				}
				if (strings.Contains(choice, "sing-box") || strings.Contains(choice, "v2box-config")) && (w.Header().Get("Content-Type") != "application/json" || !json.Valid(w.Body.Bytes())) {
					t.Fatal("invalid JSON subscription")
				}
				if strings.Contains(choice, "client=karing") {
					var config struct {
						Route struct {
							Sets []struct {
								URL string `json:"url"`
							} `json:"rule_set"`
						} `json:"route"`
					}
					if err := json.Unmarshal(w.Body.Bytes(), &config); err != nil {
						t.Fatal(err)
					}
					if len(config.Route.Sets) == 0 || len(config.Route.Sets) > 3 {
						t.Fatal("unexpected rule set count")
					}
					for _, set := range config.Route.Sets {
						u, err := url.Parse(set.URL)
						if err != nil || !u.IsAbs() || u.Query().Has("client") || set.URL != strings.ToLower(set.URL) {
							t.Fatal("invalid remote URL")
						}
						rw := httptest.NewRecorder()
						router.ServeHTTP(rw, httptest.NewRequest("GET", u.RequestURI(), nil))
						if rw.Code != 200 || !json.Valid(rw.Body.Bytes()) || rw.Header().Get("Cache-Control") != "no-store" || strings.Contains(rw.Body.String(), "test-secret") {
							t.Fatalf("rules: %d %s", rw.Code, rw.Body.String())
						}
						q := u.Query()
						q.Set("revision", "stale")
						u.RawQuery = q.Encode()
						rw = httptest.NewRecorder()
						router.ServeHTTP(rw, httptest.NewRequest("GET", u.RequestURI(), nil))
						if rw.Code != 404 {
							t.Fatal("stale revision accepted")
						}
					}
				}
				bad := httptest.NewRecorder()
				router.ServeHTTP(bad, httptest.NewRequest(http.MethodGet, "/s/1"+app+"0"+code+"/missing", nil))
				if bad.Code != 400 {
					t.Fatal("invalid profile accepted", bad.Code)
				}
				expected := config.ConfigVersionMS
				config.ConfigVersionMS++
				config.EndpointHost = "new.example"
				config.EndpointPort = 8443
				if err = st.UpdateHysteria2NodeConfig(config, expected, nil); err != nil {
					t.Fatal(err)
				}
				w = request()
				if w.Code != 200 || !strings.Contains(w.Body.String(), "new.example") {
					t.Fatalf("stable URL did not update: %d", w.Code)
				}
				expected = config.ConfigVersionMS
				config.ConfigVersionMS++
				config.EndpointHost = "old.example"
				config.EndpointPort = 443
				if err = st.UpdateHysteria2NodeConfig(config, expected, nil); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestHiddifyAWGSubscriptionFreshnessAndAccess(t *testing.T) {
	for _, mode := range []string{"fresh", "expired", "revoked", "held-connection", "deleted-connection", "held-user", "deleted-user"} {
		t.Run(mode, func(t *testing.T) {
			raw, err := storage.OpenSQLite(t.TempDir() + "/test.db")
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			st, err := storage.WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
			if err != nil {
				t.Fatal(err)
			}
			user, err := st.CreateUser(model.User{Username: "subscription-test"})
			if err != nil {
				t.Fatal(err)
			}
			node, err := st.CreateNode(model.Node{Name: "Test", Type: model.NodeTypeNativeAmneziaWG})
			if err != nil {
				t.Fatal(err)
			}
			config, err := st.CreateAmneziaWGNodeConfig(model.AmneziaWGNodeConfig{NodeID: node.ID, EndpointHost: "old.example", EndpointPort: 51820, ServerPrivateKey: "private", ServerPublicKey: "public", H1: "100", H2: "200", H3: "300", H4: "400", DNS: "1.1.1.1"})
			if err != nil {
				t.Fatal(err)
			}
			bundle, err := st.CreateConnectionBundle(model.ConnectionBundle{Connection: model.Connection{UserID: user.ID, NodeID: node.ID, Protocol: model.ProtocolAmneziaWG, Name: "Phone"}, AmneziaWGMaterial: &model.AmneziaWGConnectionMaterial{ClientPrivateKey: "private", ClientPublicKey: "public", PresharedKey: "psk", AssignedIPv4: "10.8.1.2"}})
			if err != nil {
				t.Fatal(err)
			}
			record, err := st.ReusableConnectionSubscriptionToken(bundle.Connection.ID, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			token := record.Token
			code, err := st.SubscriptionCode(token)
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasSuffix(mode, "connection") {
				status := model.ConnectionStatusHeld
				if mode == "deleted-connection" {
					status = model.ConnectionStatusDeleted
				}
				if _, err = st.UpdateConnectionDesiredStatus(bundle.Connection.ID, status); err != nil {
					t.Fatal(err)
				}
			}
			if strings.HasSuffix(mode, "user") {
				status := model.UserStatusHeld
				if mode == "deleted-user" {
					status = model.UserStatusDeleted
				}
				if _, err = st.UpdateUserStatus(user.ID, status); err != nil {
					t.Fatal(err)
				}
			}

			router := chi.NewRouter()
			New(Config{Store: subscriptionStateStore{st, mode}}).Mount(router)
			path := "/s/1b0" + code + "/all"
			request := func(path string) *httptest.ResponseRecorder {
				w := httptest.NewRecorder()
				router.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
				return w
			}
			w := request(path)
			if mode != "fresh" {
				if w.Code != 403 {
					t.Fatalf("access bypass: %d", w.Code)
				}
				return
			}
			if w.Code != 200 || !json.Valid(w.Body.Bytes()) || w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("bad response %d", w.Code)
			}
			expected := config.ConfigVersionMS
			config.ConfigVersionMS++
			config.EndpointHost = "new.example"
			config.EndpointPort = 51999
			config.PersistentKeepalive = 31
			if err = st.UpdateAmneziaWGNodeConfig(config, expected, 1, nil); err != nil {
				t.Fatal(err)
			}
			w = request(path)
			var updated struct {
				Endpoints []struct {
					Peers []struct {
						Address   string `json:"address"`
						Port      int    `json:"port"`
						Keepalive int    `json:"persistent_keepalive_interval"`
					} `json:"peers"`
				} `json:"endpoints"`
			}
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &updated) != nil || len(updated.Endpoints) != 1 || len(updated.Endpoints[0].Peers) != 1 {
				t.Fatal("invalid updated subscription")
			}
			peer := updated.Endpoints[0].Peers[0]
			if peer.Address != "new.example" || peer.Port != 51999 || peer.Keepalive != 31 {
				t.Fatal("stale subscription")
			}
			if request("/s/1b0"+code+"/other").Code == 200 {
				t.Fatal("invalid profile accepted")
			}

		})
	}
}
