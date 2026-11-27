package ddns

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDesecRegistration(t *testing.T) {
	exists := false
	posts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Token secret" {
			t.Error("incorrect authorization")
		}
		if r.Method == "POST" {
			posts++
			var body map[string]string
			json.NewDecoder(r.Body).Decode(&body)
			if len(body) != 1 || body["name"] != "mine.dedyn.io" {
				t.Error(body)
			}
			exists = true
			w.WriteHeader(201)
		} else if r.URL.Path != "/domains/mine.dedyn.io/" {
			t.Error(r.URL.Path)
		} else if !exists {
			w.WriteHeader(404)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"name": "mine.dedyn.io"})
	}))
	defer srv.Close()
	c := NewDesec()
	c.base = srv.URL
	e := Entry{Domain: "dedyn.io", Subdomain: "mine", Token: "secret"}
	for _, create := range []bool{true, true, false} {
		id, err := c.Connect(context.Background(), e, create)
		if err != nil || id != "mine.dedyn.io" {
			t.Fatal(id, err)
		}
	}
	if posts != 1 {
		t.Fatal(posts)
	}
}
func TestDesecInterruptedRegistration(t *testing.T) {
	gets := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			w.WriteHeader(400)
			return
		}
		gets++
		if gets == 1 {
			w.WriteHeader(404)
			return
		}
		w.Write([]byte(`{"name":"mine.dedyn.io"}`))
	}))
	defer srv.Close()
	c := NewDesec()
	c.base = srv.URL
	if id, err := c.Connect(context.Background(), Entry{Domain: "dedyn.io", Subdomain: "mine", Token: "secret"}, true); err != nil || id != "mine.dedyn.io" {
		t.Fatal(id, err)
	}
}

const testCFZone = "0123456789abcdef0123456789abcdef"

func TestCloudflareNamespace(t *testing.T) {
	marker := false
	posts := 0
	conflict := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Error("incorrect authorization")
		}
		var result any
		if r.URL.Path == "/zones" {
			result = []cfZone{{ID: testCFZone, Name: "example.com", Status: "active"}}
		} else if r.Method == "POST" {
			posts++
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if body["type"] != "TXT" || body["name"] != "_lazgate.vpn.example.com" || body["content"] != namespaceMarker {
				t.Error(body)
			}
			if _, ok := body["proxied"]; ok {
				t.Error("TXT must not be proxied")
			}
			marker = true
			result = cfRecord{ID: "record"}
		} else if r.URL.Query().Get("name") == "vpn.example.com" {
			result = []cfRecord{}
			if conflict {
				result = []cfRecord{{Type: "CNAME", Name: "vpn.example.com", Content: "elsewhere.example"}}
			}
		} else {
			result = []cfRecord{}
			if marker {
				result = []cfRecord{{Name: "_lazgate.vpn.example.com", Type: "TXT", Content: namespaceMarker}}
			}
		}
		if r.Method != "GET" && r.Method != "POST" {
			t.Error("unexpected destructive request", r.Method)
		}
		json.NewEncoder(w).Encode(map[string]any{"success": true, "result": result})
	}))
	defer srv.Close()
	c := NewCloudflare()
	c.base = srv.URL
	e := Entry{Domain: "example.com", Subdomain: "vpn", Token: "secret"}
	for _, create := range []bool{true, true, false} {
		id, err := c.Connect(context.Background(), e, create)
		if err != nil || id != testCFZone {
			t.Fatal(id, err)
		}
	}
	if posts != 1 {
		t.Fatal(posts)
	}
	conflict = true
	if _, err := c.Connect(context.Background(), e, true); err == nil {
		t.Fatal("accepted CNAME conflict")
	}
	if posts != 1 {
		t.Fatal("changed existing records")
	}
}
func TestCloudflareDomainPagination(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		page := r.URL.Query().Get("page")
		if r.URL.Query().Get("per_page") != "50" {
			t.Error(r.URL.String())
		}
		fmt.Fprintf(w, `{"success":true,"result":[{"name":"domain%s.com","status":"active"},{"name":"pending.com","status":"pending"}],"result_info":{"total_pages":2}}`, page)
	}))
	defer srv.Close()
	c := NewCloudflare()
	c.base = srv.URL
	names, err := c.Domains(context.Background(), "secret")
	if err != nil || len(names) != 2 || calls != 2 {
		t.Fatal(names, calls, err)
	}
}
func TestCloudflareRejectsUnownedZone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Fatal("must not register domains")
		}
		w.Write([]byte(`{"success":true,"result":[]}`))
	}))
	defer srv.Close()
	c := NewCloudflare()
	c.base = srv.URL
	if _, err := c.Connect(context.Background(), Entry{Domain: "other.com", Subdomain: "vpn", Token: "secret"}, true); err == nil {
		t.Fatal("accepted unknown domain")
	}
}
func TestTimewebNamespace(t *testing.T) {
	exists := false
	posts := 0
	interrupted := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Error("incorrect authorization")
		}
		sub := twSubdomain{ID: 9, FQDN: "vpn.example.com"}
		if r.Method == "POST" {
			posts++
			if r.URL.Path != "/domains/example.com/subdomains/vpn" {
				t.Error(r.URL.Path)
			}
			exists = true
			if interrupted {
				w.WriteHeader(409)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"subdomain": sub})
			return
		}
		if r.URL.Path != "/domains/example.com" {
			t.Error(r.URL.Path)
		}
		domain := twDomain{ID: 7, FQDN: "example.com"}
		if exists {
			domain.Subdomains = []twSubdomain{sub}
		}
		json.NewEncoder(w).Encode(map[string]any{"domain": domain})
	}))
	defer srv.Close()
	c := NewTimeweb()
	c.base = srv.URL
	e := Entry{Domain: "example.com", Subdomain: "vpn", Token: "secret"}
	for _, create := range []bool{true, true, false} {
		id, err := c.Connect(context.Background(), e, create)
		if err != nil || id != "9" {
			t.Fatal(id, err)
		}
	}
	if posts != 1 {
		t.Fatal(posts)
	}
}
func TestTimewebDomainPagination(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		domains := []twDomain{}
		if r.URL.Query().Get("offset") == "0" {
			for i := 0; i < 100; i++ {
				domains = append(domains, twDomain{FQDN: fmt.Sprintf("domain%d.com", i)})
			}
		} else {
			domains = append(domains, twDomain{FQDN: "last.com"}, twDomain{FQDN: "technical.com", Technical: true})
		}
		json.NewEncoder(w).Encode(map[string]any{"domains": domains, "meta": map[string]int{"total": 102}})
	}))
	defer srv.Close()
	c := NewTimeweb()
	c.base = srv.URL
	names, err := c.Domains(context.Background(), "secret")
	if err != nil || calls != 2 || len(names) != 101 {
		t.Fatal(names, calls, err)
	}
}
func TestProviderErrorsDoNotLeakTokens(t *testing.T) {
	for _, status := range []int{401, 403, 429, 500, 302, 200} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			hits := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits++
				w.Header().Set("Location", "/redirect")
				w.WriteHeader(status)
				w.Write([]byte("secret echoed by provider"))
			}))
			defer srv.Close()
			d := NewDesec()
			d.base = srv.URL
			cf := NewCloudflare()
			cf.base = srv.URL
			tw := NewTimeweb()
			tw.base = srv.URL
			for _, p := range []Registrar{d, cf, tw} {
				before := hits
				_, err := p.Connect(context.Background(), Entry{Domain: "example.com", Subdomain: "vpn", Token: "secret"}, false)
				if err == nil || strings.Contains(err.Error(), "secret") || hits-before != 1 {
					t.Fatal(err, hits-before)
				}
			}
		})
	}
}
func TestRegisteredDomainValidation(t *testing.T) {
	for _, p := range []Provider{Cloudflare, Timeweb} {
		for _, domain := range []string{"example.com", "xn--e1afmkfd.xn--p1ai"} {
			e := Entry{Name: "test", Provider: p, Domain: domain, Subdomain: "vpn", Token: "secret"}
			if err := Validate(&e); err != nil {
				t.Fatal(err)
			}
		}
		for _, domain := range []string{"example.com/other", "example.com?key=x", "https://example.com", "127.0.0.1:80", "example.com\n"} {
			e := Entry{Name: "test", Provider: p, Domain: domain, Subdomain: "vpn", Token: "secret"}
			if domain == "example.com\n" {
				continue
			}
			if Validate(&e) == nil {
				t.Fatal("unsafe domain", domain)
			}
		}
	}
}
