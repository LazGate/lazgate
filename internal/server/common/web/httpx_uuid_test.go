package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"laz/internal/common/util"
)

func TestParseUUID(t *testing.T) {
	for _, raw := range []string{"", "node-one", "00000000-0000-0000-0000-000000000000", "10000000000040008000000000000001", " 10000000-0000-4000-8000-000000000001"} {
		w := httptest.NewRecorder()
		if id, ok := ParseUUID(w, raw); ok || !id.IsZero() || w.Code != http.StatusBadRequest {
			t.Fatalf("accepted invalid UUID %q: %v, %d", raw, id, w.Code)
		}
	}
	w := httptest.NewRecorder()
	id, ok := ParseUUID(w, "ABCDEF01-2345-4678-9012-345678901234")
	if !ok || id.String() != "abcdef01-2345-4678-9012-345678901234" {
		t.Fatalf("UUID: %v", id)
	}
}

func TestDecodeUUIDRejectsMalformedInput(t *testing.T) {
	for _, raw := range []string{`{"id":"bad"}`, `{"id":""}`, `{"id":16}`, `{"id":"00000000-0000-0000-0000-000000000000"}`} {
		w := httptest.NewRecorder()
		var input struct {
			ID util.UUID `json:"id"`
		}
		if Decode(w, httptest.NewRequest("POST", "/", strings.NewReader(raw)), &input) || w.Code != http.StatusBadRequest {
			t.Fatalf("accepted %s", raw)
		}
	}
}
