package web

import (
	"context"
	"encoding/json"
	"laz/internal/common/util"
	"laz/internal/server/agent/preflight"
	store "laz/internal/server/storage"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInstallPreflightDoesNotCreateOperationOrPersistPassword(t *testing.T) {
	st, err := store.OpenSQLite(t.TempDir() + "/db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	app := &App{store: st, operations: testOperationJournal(t)}
	for _, handler := range []http.HandlerFunc{app.installHysteria2Node, app.installAWGNode, app.installMasqueNode} {
		w := httptest.NewRecorder()
		handler(w, operationTestRequest(httptest.NewRequest("POST", "/?check=1", strings.NewReader(`{"allow_package_upgrade":false,"node_name":"test","ssh_host":"invalid","bootstrap_password":"sensitive-bootstrap-password"}`))))
		var report preflight.Report
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &report) != nil || report.OK || len(report.Checks) == 0 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "sensitive-bootstrap-password") {
			t.Fatal("password leaked")
		}
	}
	ops, err := app.operations.ListOperations(context.Background(), util.UUID{})
	if err != nil || len(ops) != 0 {
		t.Fatal(ops, err)
	}
	if len(st.ListNodes()) != 0 {
		t.Fatal("preflight created node")
	}
}

func TestInstallationRequiresExplicitUpgradeChoice(t *testing.T) {
	app := &App{}
	for _, handler := range []http.HandlerFunc{app.installHysteria2Node, app.installAWGNode, app.installMasqueNode} {
		for _, body := range []string{`{}`, `{"allow_package_upgrade":null}`} {
			w := httptest.NewRecorder()
			handler(w, operationTestRequest(httptest.NewRequest("POST", "/?check=1", strings.NewReader(body))))
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "Choose whether") {
				t.Fatalf("missing choice accepted: %d %s", w.Code, w.Body.String())
			}
		}
	}
}
