package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestConnectRejectsMalformedToken(t *testing.T) {
	a := New(Config{})
	w := httptest.NewRecorder()
	a.connectPage(w, httptest.NewRequest(http.MethodGet, "/client/invalid", nil))
	if w.Code != http.StatusNotFound {
		t.Fatal(w.Code)
	}
}
