package installer

import (
	"bytes"
	"encoding/json"
	"laz/internal/common/security/token"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	Release = "v1.2.3"
	os.Exit(m.Run())
}

func TestReleaseIsNotUserConfiguration(t *testing.T) {
	if _, err := decodeConfig(strings.NewReader(`{"version":"v9.9.9"}`)); err == nil {
		t.Fatal("user-supplied release accepted")
	}
	e := testEngine(t)
	if e.state.Release != Release {
		t.Fatal("operation release was not stamped")
	}
	e.state.Release = "v9.9.9"
	if err := atomicJSON(filepath.Join(e.dir, "state.json"), e.state); err != nil {
		t.Fatal(err)
	}
	if err := e.refresh(); err == nil {
		t.Fatal("different release accepted")
	}
}

func testEngine(t *testing.T) *Engine {
	t.Helper()
	d, tempErr := os.MkdirTemp("/tmp", "laz-installer-test-")
	if tempErr != nil {
		t.Fatal(tempErr)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	if err := os.Chmod(d, 0700); err != nil {
		t.Fatal(err)
	}
	e, err := load(d)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := token.New()
	e.access = Access{Secret: s, Expires: time.Now().Add(time.Minute), ID: e.state.ID}
	return e
}
func request(e *Engine, method, path, host, origin, bearer, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(body))
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if bearer != "" {
		r.Header.Set("Authorization", "Bearer "+bearer)
	}
	w := httptest.NewRecorder()
	e.handler().ServeHTTP(w, r)
	return w
}
func TestAccessBoundary(t *testing.T) {
	e := testEngine(t)
	host := "127.0.0.1:23456"
	origin := "http://" + host
	for _, tc := range []struct {
		name, host, origin, body string
		code                     int
	}{
		{"untrusted host", "evil.example:80", "", `{}`, 403},
		{"foreign origin", host, "http://evil.example", `{}`, 403},
		{"missing origin", host, "", `{}`, 403},
		{"wrong secret", host, origin, `{"secret":"bad"}`, 401},
		{"valid", host, origin, `{"secret":"` + e.access.Secret.String() + `"}`, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := request(e, "POST", "/api/session", tc.host, tc.origin, "", tc.body)
			if w.Code != tc.code {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
		})
	}
	w := request(e, "GET", "/api/state", host, "", "", "")
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	w = request(e, "POST", "/api/session", host, origin, "", `{"secret":"`+e.access.Secret.String()+`"}`)
	var s map[string]string
	json.Unmarshal(w.Body.Bytes(), &s)
	w = request(e, "GET", "/api/state", host, "", s["session"], "")
	if w.Code != 200 || strings.Contains(w.Body.String(), e.access.Secret.String()) {
		t.Fatal(w.Code, w.Body)
	}
	w = request(e, "POST", "/api/finish", host, "", s["session"], "{}")
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	parsed, _ := token.Parse(s["session"])
	e.sessions[parsed] = time.Now().Add(-time.Second)
	if w = request(e, "GET", "/api/state", host, "", s["session"], ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	e.access.Expires = time.Now().Add(-time.Second)
	if w = request(e, "POST", "/api/session", host, origin, "", `{"secret":"`+e.access.Secret.String()+`"}`); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w = request(e, "POST", "/control/renew", host, origin, e.access.Secret.String(), ""); w.Code != 405 {
		t.Fatal(w.Code)
	}
	if w = request(e, "POST", "/control/renew", host, "", e.access.Secret.String(), ""); w.Code != 405 {
		t.Fatal(w.Code)
	}
}
func TestValidation(t *testing.T) {
	for _, mutate := range []func(*Config){func(c *Config) { c.Domain = "x;touch /tmp/x" }, func(c *Config) { c.Name = "x\nLAZ_SECRET_KEY=bad" }, func(c *Config) { c.Timezone = "../../etc/passwd" }, func(c *Config) { c.TelemetryRetentionDays = 0 }, func(c *Config) { c.HeartbeatIntervalSeconds = 3601 }} {
		c := DefaultConfig()
		mutate(&c)
		if len(c.Validate()) == 0 {
			t.Fatalf("accepted %#v", c)
		}
	}
	c := DefaultConfig()
	c.Name = "Мой VPN \"$service\""
	c.Timezone = "Europe/Moscow"
	if e := c.Validate(); len(e) > 0 {
		t.Fatal(e)
	}
}
func TestPortFallbackAndExhaustion(t *testing.T) {
	old := Ports
	defer func() { Ports = old }()
	a, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := b.Addr().(*net.TCPAddr).Port
	b.Close()
	Ports = []int{a.Addr().(*net.TCPAddr).Port, p}
	l, err := bind()
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if l.Addr().(*net.TCPAddr).IP.String() != "127.0.0.1" {
		t.Fatal(l.Addr())
	}
	if _, err := bind(); err == nil {
		t.Fatal("accepted occupied ports")
	}
}
func TestLockAndStatePersistence(t *testing.T) {
	e := testEngine(t)
	f, err := lock(e.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if other, err := lock(e.dir); err == nil {
		other.Close()
		t.Fatal("second installer acquired lock")
	}
	e.state.Status = "error"
	atomicJSON(filepath.Join(e.dir, "state.json"), e.state)
	loaded, err := load(e.dir)
	if err != nil || loaded.state.ID != e.state.ID || loaded.state.Status != "error" {
		t.Fatal(err, loaded)
	}
	info, _ := os.Stat(filepath.Join(e.dir, "state.json"))
	if info.Mode().Perm() != 0600 {
		t.Fatal(info.Mode())
	}
}
func TestAssetsAreSelfContained(t *testing.T) {
	for _, name := range []string{"index.html", "app.js", "i18n.js", "style.css"} {
		b, err := assets.ReadFile("web/" + name)
		if err != nil || len(b) == 0 {
			t.Fatal(name, err)
		}
		if bytes.Contains(b, []byte("cdn.")) {
			t.Fatal("external asset")
		}
	}
}
func TestDependencyBoundary(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "laz/cmd/lazgate-installer")
	b, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Fields(string(b)) {
		if strings.HasPrefix(line, "laz/internal/server") || strings.HasPrefix(line, "laz/internal/agent") || strings.HasPrefix(line, "laz/generated/") {
			t.Fatal("installer imports", line)
		}
	}
	for _, cmdName := range []string{"laz", "lazgate-hysteria-agent", "lazgate-amnezia-agent"} {
		b, err := exec.Command("go", "list", "-deps", "laz/cmd/"+cmdName).Output()
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte("laz/internal/installer")) {
			t.Fatal(cmdName, "imports installer")
		}
	}
}
func TestConnectRejectsForeignIdentity(t *testing.T) {
	e := testEngine(t)
	l, err := net.Listen("unix", filepath.Join(e.dir, "control.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reply(w, Access{}) })}
	defer server.Close()
	go server.Serve(l)
	atomicJSON(e.dir+"/access.json", e.access)
	if err := Connect(e.dir, &bytes.Buffer{}); err == nil {
		t.Fatal("foreign identity accepted")
	}
}
func TestSSHControlRenewsExpiredAccessOverPrivateSocket(t *testing.T) {
	e := testEngine(t)
	e.access.Expires = time.Now().Add(-time.Hour)
	l, err := net.Listen("unix", filepath.Join(e.dir, "control.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	server := &http.Server{Handler: http.HandlerFunc(e.renewHandler)}
	defer server.Close()
	go server.Serve(l)
	atomicJSON(e.dir+"/access.json", e.access)
	if w := request(e, "GET", "/api/identity", "127.0.0.1:3333", "", e.access.Secret.String(), ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	var output bytes.Buffer
	if err := Connect(e.dir, &output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), e.state.ID.String()) {
		t.Fatal("missing identity")
	}
	if w := request(e, "GET", "/api/identity", "127.0.0.1:3333", "", e.access.Secret.String(), ""); w.Code != 200 {
		t.Fatal(w.Code)
	}
}

func TestDecodeConfigAbsentVersusExplicitInvalid(t *testing.T) {
	c, err := decodeConfig(strings.NewReader(`{}`))
	if err != nil || c != DefaultConfig() {
		t.Fatal(c, err)
	}
	for _, body := range []string{`null`, `{"name":null}`, `{"telemetry_retention_days":null}`, `{"telemetry_retention_days":"14"}`, `{"unknown":1}`, `{} {}`} {
		if _, err := decodeConfig(strings.NewReader(body)); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
	for _, body := range []string{`{"name":""}`, `{"telemetry_retention_days":0}`} {
		c, err := decodeConfig(strings.NewReader(body))
		if err != nil || len(c.Validate()) == 0 {
			t.Fatalf("silently defaulted %s: %#v %v", body, c, err)
		}
	}
}

func TestScriptDefaultsAndPersistedState(t *testing.T) {
	e := testEngine(t)
	if e.state.Config != DefaultConfig() {
		t.Fatal("Go and runner defaults differ")
	}
	e.state.Status = "running"
	e.state.Steps[0].Status = "done"
	e.state.Steps[1].Status = "running"
	if err := atomicJSON(filepath.Join(e.dir, "state.json"), e.state); err != nil {
		t.Fatal(err)
	}
	reopened, err := load(e.dir)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.state.Status != "error" || reopened.state.Steps[0].Status != "done" || reopened.state.Steps[1].Status != "error" {
		t.Fatal(reopened.state)
	}
}

func TestLauncherPresenceAndLateUFWConfirmation(t *testing.T) {
	e := testEngine(t)
	host := "127.0.0.1:23456"
	body := `{"id":"` + e.state.ID.String() + `"}`
	post := func(origin, secret, body string) int {
		return request(e, "POST", "/api/launcher", host, origin, secret, body).Code
	}
	if post("http://"+host, e.access.Secret.String(), body) != 401 || post("", "bad", body) != 401 ||
		post("", e.access.Secret.String(), `{"id":"wrong"}`) != 409 || !e.launcherSeen.IsZero() {
		t.Fatal("foreign heartbeat affected launcher presence")
	}
	if post("", e.access.Secret.String(), body) != 204 || time.Since(e.launcherSeen) >= launcherInterval {
		t.Fatal("missing heartbeat")
	}
	r := ufwReceipt{ID: e.state.ID, Operation: e.state.ID, Phase: "rolled_back", Deadline: time.Now().Add(-time.Minute).Unix()}
	if err := atomicJSON(filepath.Join(e.dir, "ufw.json"), r); err != nil {
		t.Fatal(err)
	}
	if post("", e.access.Secret.String(), strings.TrimSuffix(body, "}")+`,"attempt":"`+r.ID.String()+`","proof":"late"}`) != 409 {
		t.Fatal("accepted late confirmation")
	}
}
