package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"laz/internal/common/util"
	agentprotocol "laz/internal/server/agent/common"
	"laz/internal/server/common/model"
)

func TestDiagnosticReturnsDataInSameResponse(t *testing.T) {
	id := util.MustParse("10000000-0000-4000-8000-000000000001")
	request := httptest.NewRequest(http.MethodPost, "/", nil)
	app := App{runDiagnostic: func(ctx context.Context, node model.Node, command string) (string, error) {
		if ctx != request.Context() || node.ID != id || command != "CollectLogs" {
			t.Fatal("diagnostic request was not forwarded")
		}
		return "line one\nline two", nil
	}}
	w := httptest.NewRecorder()
	app.serveDiagnostic(w, request, model.Node{ID: id}, "CollectLogs")
	var response map[string]string
	err := json.Unmarshal(w.Body.Bytes(), &response)
	if err != nil || w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || response["result"] != "line one\nline two" {
		t.Fatalf("unexpected response: %d %s (%v)", w.Code, w.Body.String(), err)
	}
}

func TestDiagnosticDistinguishesOfflineAndTimeout(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
	}{
		{agentprotocol.ErrAgentNodeNotConnected, http.StatusServiceUnavailable},
		{agentprotocol.ErrAgentSessionReplaced, http.StatusServiceUnavailable},
		{context.DeadlineExceeded, http.StatusGatewayTimeout},
	} {
		app := App{runDiagnostic: func(context.Context, model.Node, string) (string, error) { return "", tc.err }}
		w := httptest.NewRecorder()
		app.serveDiagnostic(w, httptest.NewRequest(http.MethodPost, "/", nil), model.Node{}, "CollectLogs")
		if w.Code != tc.status {
			t.Fatalf("%v: HTTP %d, want %d", tc.err, w.Code, tc.status)
		}
	}
}
