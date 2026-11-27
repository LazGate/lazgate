package web

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDynamicBlankPage(t *testing.T) {
	value := "<h1>First</h1>"
	var failure error
	a := New(Config{GetBlankPage: func() (string, error) { return value, failure }})
	for _, html := range []string{value, "<h1>Second</h1>", ""} {
		value = html
		r := httptest.NewRecorder()
		a.blankPage(r, httptest.NewRequest("GET", "/", nil))
		want := html
		if want == "" {
			want = "Blank page"
		}
		if r.Code != 200 || !strings.Contains(r.Body.String(), want) {
			t.Fatal(r.Body.String())
		}
		if !strings.Contains(r.Header().Get("Content-Security-Policy"), "sandbox;") {
			t.Fatal("blank page must be sandboxed")
		}
	}
	failure = errors.New("private database failure")
	r := httptest.NewRecorder()
	a.blankPage(r, httptest.NewRequest("GET", "/", nil))
	if r.Code != 503 || strings.Contains(r.Body.String(), failure.Error()) {
		t.Fatal(r.Body.String())
	}
}
