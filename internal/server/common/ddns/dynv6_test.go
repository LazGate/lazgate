package ddns

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDynv6RegisterAndRecover(t *testing.T) {
	exists := false
	creates := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Error("missing token")
		}
		if r.URL.RawQuery != "" {
			t.Error("credentials must not be in URL")
		}
		switch r.Method {
		case "GET":
			if !exists {
				w.WriteHeader(404)
				return
			}
		case "POST":
			creates++
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if len(body) != 1 || body["name"] != "mine.v6.rocks" {
				t.Error("unexpected IP or name", body)
			}
			exists = true
		default:
			t.Error("unexpected mutation", r.Method)
		}
		json.NewEncoder(w).Encode(zone{ID: 42, Name: "mine.v6.rocks"})
	}))
	defer srv.Close()
	c := &Dynv6Client{client: srv.Client(), base: srv.URL}
	e := Entry{Provider: Dynv6, Domain: "v6.rocks", Subdomain: "mine", Token: "secret"}
	for i := 0; i < 3; i++ {
		id, err := c.Connect(context.Background(), e, true)
		if err != nil || id != "42" {
			t.Fatal(id, err)
		}
	}
	if creates != 1 {
		t.Fatal("duplicate zone registrations", creates)
	}
}
func TestDynv6ErrorsAndRedirect(t *testing.T) {
	for _, status := range []int{401, 403, 404, 422, 429, 500, 302, 200} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			hits := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits++
				w.Header().Set("Location", "/leak")
				w.WriteHeader(status)
				w.Write([]byte("secret raw provider data"))
			}))
			defer srv.Close()
			c := NewDynv6()
			c.base = srv.URL
			_, err := c.Connect(context.Background(), Entry{Domain: "v6.rocks", Subdomain: "mine", Token: "secret"}, false)
			if err == nil || strings.Contains(err.Error(), "secret") {
				t.Fatal(err)
			}
			if hits != 1 {
				t.Fatal("redirect followed", hits)
			}
		})
	}
}
func TestValidation(t *testing.T) {
	for _, name := range []string{"-bad", "bad-", "bad.name", "a/b", "xn--", strings.Repeat("a", 64), ""} {
		e := Entry{Name: "test", Provider: Dynv6, Domain: "v6.rocks", Subdomain: name, Token: "secret"}
		if Validate(&e) == nil {
			t.Fatal(name)
		}
	}
	e := Entry{Name: " test ", Provider: Dynv6, Domain: "V6.ROCKS", Subdomain: "Mine-01", Token: "secret"}
	if err := Validate(&e); err != nil || e.Zone() != "mine-01.v6.rocks" {
		t.Fatal(e, err)
	}
	e.Token = "secret\nheader"
	if Validate(&e) == nil {
		t.Fatal("accepted header injection")
	}
}

func TestIDNEntryValidation(t *testing.T) {
	e := Entry{Name: "test", Provider: Cloudflare, Domain: "Пример.РФ.", Subdomain: "узел", Token: "secret"}
	if err := Validate(&e); err != nil {
		t.Fatal(err)
	}
	if e.Domain != "xn--e1afmkfd.xn--p1ai" || e.Subdomain != "xn--e1adn3a" {
		t.Fatal(e.Domain, e.Subdomain)
	}
}
