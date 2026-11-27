package web

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/crypto/ssh"
	adminauth "laz/internal/server/admin"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestSSHKeyHTTPConfirmation(t *testing.T) {
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "ssh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var current atomic.Pointer[ssh.ServerConfig]
	var authCalls atomic.Int32
	rotate := func() {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		signer, err := ssh.NewSignerFromKey(priv)
		if err != nil {
			t.Fatal(err)
		}
		config := &ssh.ServerConfig{PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) { authCalls.Add(1); return nil, nil }}
		config.AddHostKey(signer)
		current.Store(config)
	}
	rotate()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				server, _, _, err := ssh.NewServerConn(conn, current.Load())
				if err == nil {
					server.Close()
				}
			}()
		}
	}()
	_, rawPort, _ := net.SplitHostPort(listener.Addr().String())
	port, _ := strconv.Atoi(rawPort)
	a := &App{store: st, webPrefix: "/admin"}
	call := func(confirm bool, input map[string]any) *httptest.ResponseRecorder {
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/admin/api/v1/nodes/ssh-key", strings.NewReader(string(raw)))
		req = req.WithContext(adminauth.WithPrincipal(req.Context(), adminauth.Principal{Name: "owner", IdentityID: store.NewID("admin")}))
		res := httptest.NewRecorder()
		a.sshTrust(res, req, confirm)
		return res
	}
	probe := func(nodeID string) map[string]any {
		input := map[string]any{"host": "127.0.0.1", "port": port}
		if nodeID != "" {
			input = map[string]any{"node_id": nodeID}
		}
		res := call(false, input)
		if res.Code != 200 {
			t.Fatal(res.Code, res.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	first := probe("")
	if first["trusted"] != false || first["expected_key"] != "" {
		t.Fatal(first)
	}
	if key, _ := st.GetSSHHostKey("127.0.0.1", port); key != "" {
		t.Fatal("probe saved trust")
	}
	confirm := func(info map[string]any) *httptest.ResponseRecorder {
		return call(true, map[string]any{"host": info["host"], "port": info["port"], "key": info["key"], "expected_key": info["expected_key"]})
	}
	rotate()
	if res := confirm(first); res.Code != 409 {
		t.Fatal("key changed between probe and confirm", res.Code)
	}
	second := probe("")
	if res := confirm(second); res.Code != 200 {
		t.Fatal(res.Code, res.Body.String())
	}
	if got := probe(""); got["trusted"] != true {
		t.Fatal(got)
	}
	rotate()
	third := probe("")
	if third["previous_fingerprint"] != second["fingerprint"] {
		t.Fatal(third)
	}
	if res := confirm(third); res.Code != 200 {
		t.Fatal(res.Code, res.Body.String())
	}
	if res := confirm(third); res.Code != 409 {
		t.Fatal("stale confirmation accepted", res.Code)
	}
	if authCalls.Load() != 0 {
		t.Fatal("HTTP key check sent authentication")
	}
	if len(st.ListAuditLogs()) != 2 {
		t.Fatal("audit missing")
	}
	for _, protocol := range []model.NodeType{model.NodeTypeNativeHy2, model.NodeTypeNativeAmneziaWG} {
		node, err := st.CreateNode(model.Node{Name: string(protocol), Type: protocol})
		if err != nil {
			t.Fatal(err)
		}
		_, err = st.CreateNodeInstance(model.NodeInstance{NodeID: node.ID, Host: "127.0.0.1", SSHPort: port})
		if err != nil {
			t.Fatal(err)
		}
		if got := probe(node.ID.String()); got["trusted"] != true {
			t.Fatal(got)
		}
	}
}

func TestSSHKeyPermissions(t *testing.T) {
	a := &App{webPrefix: "/admin"}
	for _, path := range []string{"/nodes/ssh-key", "/nodes/ssh-key/confirm"} {
		for _, role := range []adminauth.Role{adminauth.RoleOwner, adminauth.RoleViewer} {
			req := httptest.NewRequest("POST", "/admin/api/v1"+path, nil)
			req = req.WithContext(adminauth.WithPrincipal(req.Context(), adminauth.Principal{Role: role, Permissions: adminauth.PermissionsForRole(role)}))
			res := httptest.NewRecorder()
			a.permissionGuard(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })).ServeHTTP(res, req)
			want := 204
			if role == adminauth.RoleViewer {
				want = 403
			}
			if res.Code != want {
				t.Fatal(role, path, res.Code)
			}
		}
	}
}
