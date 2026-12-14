package web

import (
	"encoding/json"
	"github.com/go-chi/chi/v5"
	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	clientsvc "laz/internal/server/client"
	"laz/internal/server/common/model"
	storage "laz/internal/server/storage"
	"laz/internal/server/subscriptions"
	"net/url"
	"time"

	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRepresentationRejectsMalformedConnectionBeforeStorage(t *testing.T) {
	app := New(Config{})
	for _, raw := range []string{`{"connection_id":"invalid"}`, `{"connection_id":42}`, `{"connection_id":"00000000-0000-0000-0000-000000000000"}`} {
		w := httptest.NewRecorder()
		app.representation(w, httptest.NewRequest(http.MethodPost, "/api/v1/representation", strings.NewReader(raw)))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("got %d", w.Code)
		}
	}
}
func TestRepresentationRequiresAuthentication(t *testing.T) {
	app := New(Config{Secret: "test"})
	for _, path := range []string{"/api/v1/representation", "/api/v1/session/representation"} {
		w := httptest.NewRecorder()
		app.representation(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`)))
		if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
			t.Fatalf("got %d", w.Code)
		}
	}
}

func TestPortalSubscriptionBodyDownloadAndQR(t *testing.T) {
	for _, awg := range []bool{false, true} {
		t.Run(map[bool]string{false: "HY2", true: "AWG"}[awg], func(t *testing.T) { testPortalSubscriptionBodyDownloadAndQR(t, awg) })
	}
}
func testPortalSubscriptionBodyDownloadAndQR(t *testing.T, awg bool) {
	raw, err := storage.OpenSQLiteWithAuth(t.TempDir()+"/portal.db", t.TempDir()+"/auth.db")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := storage.WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	user, err := st.CreateUser(model.User{Username: "portal-test"})
	if err != nil {
		t.Fatal(err)
	}
	kind := model.NodeTypeNativeHy2
	if awg {
		kind = model.NodeTypeNativeAmneziaWG
	}
	node, err := st.CreateNode(model.Node{Name: "Сервер", Type: kind})
	if err != nil {
		t.Fatal(err)
	}
	var bundle model.ConnectionBundle
	if awg {
		_, err = st.CreateAmneziaWGNodeConfig(model.AmneziaWGNodeConfig{NodeID: node.ID, EndpointHost: "awg.example", EndpointPort: 51820, ServerPublicKey: "test-key", ServerPrivateKey: "test-private", H1: "100", H2: "200", H3: "300", H4: "400", DNS: "1.1.1.1"})
		if err != nil {
			t.Fatal(err)
		}
		bundle, err = st.CreateConnectionBundle(model.ConnectionBundle{Connection: model.Connection{UserID: user.ID, NodeID: node.ID, Protocol: model.ProtocolAmneziaWG, Name: "Телефон"}, AmneziaWGMaterial: &model.AmneziaWGConnectionMaterial{ClientPrivateKey: "test-private", ClientPublicKey: "test-public", PresharedKey: "test-psk", AssignedIPv4: "10.8.1.2"}})
		if err != nil {
			t.Fatal(err)
		}
	} else {
		if _, err = st.CreateHysteria2NodeConfig(model.Hysteria2NodeConfig{NodeID: node.ID, EndpointHost: "vpn.example", EndpointPort: 443}); err != nil {
			t.Fatal(err)
		}
		bundle, err = st.CreateConnectionBundle(model.ConnectionBundle{Connection: model.Connection{UserID: user.ID, NodeID: node.ID, Protocol: model.ProtocolHysteria2, Name: "Телефон"}, Hysteria2Material: &model.Hysteria2ConnectionMaterial{Password: "test +/@", PasswordHash: "hash"}})
		if err != nil {
			t.Fatal(err)
		}

	}
	portal := accesstoken.Token{1}
	access := accesstoken.Token{3}
	if _, err = st.CreateUserPortalToken(model.UserPortalToken{UserID: user.ID, Token: portal, TokenHash: portal.Hash()}); err != nil {
		t.Fatal(err)
	}
	identity, err := st.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindUser, Login: user.Username, UserID: user.ID, Status: model.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.CreateAuthSession(model.AuthSession{IdentityID: identity.ID, TokenHash: access.Hash(), ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	app := New(Config{Store: st, Secret: "test-secret", ConnectAssets: http.NotFoundHandler(), AbsoluteURL: func(_ *http.Request, path string) string { return "https://portal.example" + path }})
	router := chi.NewRouter()
	app.Mount(router)
	for _, strong := range []bool{false, true} {
		cookieResponse := httptest.NewRecorder()
		cookieRequest := httptest.NewRequest("GET", "https://portal.example/", nil)
		prefix := "/api/v1"
		csrf := ""
		if strong {
			prefix += "/session"
			csrf = app.issueStrongCookie(cookieResponse, cookieRequest, clientsvc.StrongTokens{Access: access})
		} else {
			csrf = app.issueLiteCookie(cookieResponse, cookieRequest, portal)
		}
		request := func(method, path, body string, withCSRF bool) *httptest.ResponseRecorder {
			r := httptest.NewRequest(method, "https://portal.example"+path, strings.NewReader(body))
			for _, cookie := range cookieResponse.Result().Cookies() {
				r.AddCookie(cookie)
			}
			if withCSRF {
				r.Header.Set("X-CSRF-Token", csrf)
			}
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", "https://portal.example")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			return w
		}
		traffic := request("GET", "/api/v1/session/traffic?range=24h&user_id="+util.New().String(), "", false)
		if (strong && traffic.Code != 200) || (!strong && traffic.Code != 401 && traffic.Code != 403) {
			t.Fatalf("traffic access strong=%v: %d", strong, traffic.Code)
		}
		if strong && request("GET", "/api/v1/session/traffic?range=invalid", "", false).Code != 400 {
			t.Fatal("invalid traffic period accepted")
		}
		mixedBody, _ := json.Marshal(map[string]string{"group_id": bundle.GroupID.String(), "protocol": "hysteria2+amneziawg", "representation": "clash-mi-config"})
		mixedResponse := request("POST", prefix+"/representation", string(mixedBody), true)
		var mixed subscriptions.Export
		if mixedResponse.Code != 200 || json.Unmarshal(mixedResponse.Body.Bytes(), &mixed) != nil {
			t.Fatalf("mixed profile: %d", mixedResponse.Code)
		}
		deep, err := url.Parse(mixed.ImportURL)
		if err != nil || deep.Query().Get("url") != mixed.SubscriptionURL || !strings.Contains(mixed.SubscriptionURL, "/s/1c3") || !strings.HasSuffix(mixed.SubscriptionURL, "/all?overwrite=false") {
			t.Fatal("mixed Clash Mi link changed during import")
		}
		groupRepresentation := "happ-subscription"
		protocol := "hysteria2"
		if awg {
			groupRepresentation, protocol = "hiddify-subscription", "amneziawg"
		}
		groupBody, _ := json.Marshal(map[string]string{"group_id": bundle.GroupID.String(), "protocol": protocol, "representation": groupRepresentation})
		w := request("POST", prefix+"/representation", string(groupBody), true)
		var group subscriptions.Export
		if err := json.Unmarshal(w.Body.Bytes(), &group); w.Code != 200 || err != nil {
			t.Fatalf("group export: %d %v", w.Code, err)
		}
		groupURL, err := url.Parse(group.SubscriptionURL)
		token, tokenErr := st.ConnectionGroupToken(bundle.GroupID)
		groupCode, codeErr := st.SubscriptionCode(token)
		if err != nil || tokenErr != nil || codeErr != nil || len(groupCode) != 13 || groupURL.Path != "/s/"+map[bool]string{true: "1b2", false: "1a1"}[awg]+groupCode+"/all" ||
			groupURL.RawQuery != "" || group.Body != "" || group.Download || group.ImportURL == "" {
			t.Fatal("expected scoped group subscription without a downloadable snapshot")
		}
		if w = request("POST", prefix+"/representation/qr", string(groupBody), true); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" {
			t.Fatal("group subscription QR failed", w.Code)
		}
		if awg {
			for _, format := range []struct{ id, extension, marker string }{
				{"amnezia-vpn", "vpn", "vpn://"},
				{"amnezia-native-conf", "conf", "[Interface]"},
			} {
				body, _ := json.Marshal(map[string]string{"connection_id": bundle.Connection.ID.String(), "representation": format.id})
				w := request("POST", prefix+"/representation", string(body), true)
				var result subscriptions.Export
				if err := json.Unmarshal(w.Body.Bytes(), &result); w.Code != 200 || err != nil {
					t.Fatalf("%s export: %d %v", format.id, w.Code, err)
				}
				if !strings.HasPrefix(result.Body, format.marker) || !result.Download || result.SubscriptionURL != "" {
					t.Fatal("invalid configuration delivery", format.id)
				}
				file := request("GET", prefix+"/representations/"+bundle.Connection.ID.String()+"/"+format.id+"/download", "", false)
				if file.Code != 200 || file.Body.String() != result.Body ||
					file.Header().Get("Content-Disposition") != `attachment; filename="vpn.`+format.extension+`"` {
					t.Fatal("incorrect file", format.id, file.Code)
				}
				qr := request("POST", prefix+"/representation/qr", string(body), true)
				if format.extension == "vpn" {
					if !result.QR || result.ImportURL != result.Body || qr.Code != 200 || qr.Header().Get("Content-Type") != "application/json" {
						t.Fatal("expected .vpn import and QR series")
					}
				} else if result.QR || result.ImportURL != "" || qr.Code != 400 {
					t.Fatal("unsupported .conf actions offered")
				}
			}
		}
		ids := []string{"sing-box-config", "hiddify-subscription", "v2box-config", "clash-mi-config", "karing-config"}
		if awg {
			ids = []string{"hiddify-awg"}
		}
		for _, id := range ids {
			profile := ""
			if id == "sing-box-config" || id == "v2box-config" || id == "clash-mi-config" || id == "karing-config" {
				profile = "blocked-tg"
			}
			body, _ := json.Marshal(map[string]string{"connection_id": bundle.Connection.ID.String(), "representation": id, "profile": profile})
			w := request("POST", prefix+"/representation", string(body), true)
			if w.Code != 200 {
				t.Fatalf("export strong=%v: %d %s", strong, w.Code, w.Body.String())
			}
			var result subscriptions.Export
			if err = json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.SubscriptionURL == "" || result.Body == result.SubscriptionURL {
				t.Fatal("URL/body conflated")
			}
			u, _ := url.Parse(result.SubscriptionURL)
			link, ok := subscriptions.ParseLink(u.Path)
			if !ok || len(link.Code) != 13 || link.Protocol != "" || link.Profile != profile || link.Representation != subscriptions.GroupRepresentationID(id) || strings.Contains(result.SubscriptionURL, portal.String()) {
				t.Fatal("profile mismatch or portal token leaked")
			}
			file := request("GET", prefix+"/representations/"+bundle.Connection.ID.String()+"/"+id+"/download?profile="+profile, "", false)
			if file.Code != 200 || file.Body.String() != result.Body || file.Header().Get("Content-Type") != result.ContentType || file.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("download differs from selected profile", file.Code)
			}
			qr := request("POST", prefix+"/representation/qr", string(body), true)
			if qr.Code != 200 || qr.Header().Get("Content-Type") != "image/png" {
				t.Fatal("QR generation failed", qr.Code)
			}
			if got := request("POST", prefix+"/representation", string(body), false); got.Code == 200 {
				t.Fatal("CSRF bypass")
			}
			missing := request("GET", prefix+"/representations/"+bundle.Connection.ID.String()+"/"+id+"/download?profile=missing", "", false)
			if missing.Code != 400 {
				t.Fatal("download ignored invalid profile")
			}
		}
	}
}
