package ddns

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNumericRecordPlan(t *testing.T) {
	for _, kind := range []Provider{Dynv6, Desec, Cloudflare} {
		for _, ip := range []string{"1.1.1.1", "8.8.8.8"} {
			t.Run(string(kind)+ip, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method != "GET" {
						t.Error("preview wrote DNS")
					}
					switch kind {
					case Dynv6:
						fmt.Fprint(w, `[{"id":42,"name":"123","type":"A","data":"1.1.1.1"}]`)
					case Desec:
						fmt.Fprint(w, `[{"subname":"123","type":"A","records":["1.1.1.1"]}]`)
					case Cloudflare:
						fmt.Fprint(w, `{"success":true,"result":[{"name":"123.owned.example.","type":"A","content":"1.1.1.1"}],"result_info":{"total_pages":1}}`)
					}
				}))
				defer srv.Close()
				s, st, _, in := planFixture()
				e := st.entries[in.EntryID]
				e.Provider = kind
				e.ZoneID = "17"
				if kind == Cloudflare {
					e.ZoneID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
				}
				st.entries[in.EntryID] = e
				switch kind {
				case Dynv6:
					c := NewDynv6()
					c.base = srv.URL
					s.providers[kind] = c
				case Desec:
					c := NewDesec()
					c.base = srv.URL
					s.providers[kind] = c
				case Cloudflare:
					c := NewCloudflare()
					c.base = srv.URL
					s.providers[kind] = c
				}
				in.Subdomain = "123"
				in.IPMode = "v4"
				in.IPv4 = ip
				in.IPv6 = ""
				p, err := s.Preview(context.Background(), in)
				if err != nil {
					t.Fatal(err)
				}
				if len(p.Initial) != 1 || p.Initial[0].Value != "1.1.1.1" {
					t.Fatal("existing numeric name disappeared", p)
				}
				if ip == "1.1.1.1" {
					if len(p.Actions) != 0 {
						t.Fatal("matching address mutated", p)
					}
				} else if len(p.Actions) != 1 || len(p.Actions[0].Before) != 1 {
					t.Fatal("replacement became creation", p)
				}
			})
		}
	}
}

func TestRecordNameNormalization(t *testing.T) {
	for _, v := range []string{"123", "123.", "123.OWNED.EXAMPLE."} {
		if !recordNameMatches(v, "123", "Owned.Example.") {
			t.Fatal(v)
		}
	}
	if !recordNameMatches("xn--e1afmkfd", "пример", "owned.example") {
		t.Fatal("IDN regression")
	}
	for _, v := range []string{"124", "123.foreign.example", "123..owned.example", "123.owned.example.foreign"} {
		if recordNameMatches(v, "123", "owned.example") {
			t.Fatal(v)
		}
	}
}

func TestProviderDiagnosticReachesErrorAndObserver(t *testing.T) {
	for _, payload := range []string{
		`{"ttl":["Ensure this value is greater than or equal to 3600."]}`,
		`{"errors":[{"code":1004,"message":"minimum TTL is 3600"}]}`,
		`{"error":{"message":"minimum TTL is 3600"}}`,
		`{"detail":"minimum TTL is 3600"}`,
	} {
		t.Run(payload, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(400); fmt.Fprint(w, payload) }))
			defer srv.Close()
			observed := ""
			ctx := WithObserver(context.Background(), func(context.Context, string, string, string) (func(int, error) error, error) {
				return func(status int, err error) error {
					if status != 400 {
						t.Error(status)
					}
					observed = err.Error()
					return nil
				}, nil
			})
			c := NewDesec()
			c.base = srv.URL
			err := c.CreateRecord(ctx, Entry{Domain: "owned.example", Token: "fixture-token"}, "123", Record{"A", "1.1.1.1"})
			var pe *ProviderError
			if !errors.As(err, &pe) || pe.Status != 400 || !strings.Contains(err.Error(), "3600") || observed != err.Error() {
				t.Fatal(err, observed)
			}
		})
	}
}

func TestProviderDiagnosticSecretAndSizeBoundaries(t *testing.T) {
	body := map[string]any{
		"detail":  "minimum TTL 3600; fixture-token; Authorization: Bearer unseen-credential; password=hidden-value; https://user:pass@provider.invalid/?token=query-secret\n\x1b next",
		"token":   "response-credential",
		"message": "response-credential",
		"records": []string{"private-txt"}, "request": map[string]string{"message": "private-echo"},
	}
	raw, _ := json.Marshal(body)
	detail := providerDiagnostic(strings.NewReader(string(raw)), "fixture-token", nil)
	for _, secret := range []string{"fixture-token", "unseen-credential", "hidden-value", "response-credential", "query-secret", "private-txt", "private-echo", "\n", "\x1b"} {
		if strings.Contains(detail, secret) {
			t.Fatalf("diagnostic leaked %q", secret)
		}
	}
	if !strings.Contains(detail, "3600") {
		t.Fatal("lost useful reason")
	}
	for _, raw := range []string{`<html>private-echo</html>`, `{"detail":"broken`, strings.Repeat("x", 16385)} {
		if providerDiagnostic(strings.NewReader(raw), "fixture", nil) != "" {
			t.Fatal("accepted raw or oversized response")
		}
	}
	raw, _ = json.Marshal(map[string]string{"detail": strings.Repeat("x", 4000)})
	if len([]rune(providerDiagnostic(strings.NewReader(string(raw)), "fixture", nil))) > 530 {
		t.Fatal("unbounded diagnostic")
	}
}

func TestExpectedProviderStatusesRemainRecoverable(t *testing.T) {
	for _, kind := range []Provider{Dynv6, Desec} {
		for _, created := range []bool{false, true} {
			t.Run(fmt.Sprint(kind, created), func(t *testing.T) {
				reads := 0
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method == "POST" {
						w.WriteHeader(409)
						fmt.Fprint(w, `{"detail":"account domain limit reached"}`)
						return
					}
					reads++
					if reads == 1 || !created {
						w.WriteHeader(404)
						fmt.Fprint(w, `{"detail":"not found"}`)
						return
					}
					fmt.Fprint(w, `{"name":"owned.example","id":17}`)
				}))
				defer srv.Close()
				var c Registrar
				if kind == Dynv6 {
					v := NewDynv6()
					v.base = srv.URL
					c = v
				} else {
					v := NewDesec()
					v.base = srv.URL
					c = v
				}
				_, err := c.Connect(context.Background(), Entry{Domain: "owned.example", Token: "fixture"}, true)
				if created {
					if err != nil {
						t.Fatal(err)
					}
				} else if err == nil || !strings.Contains(err.Error(), "account domain limit reached") {
					t.Fatal("lost creation error after failed recovery", err)
				}
			})
		}
	}
	t.Run("timeweb missing name", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }))
		defer srv.Close()
		c := NewTimeweb()
		c.base = srv.URL
		rows, err := c.Records(context.Background(), Entry{Domain: "owned.example", Token: "fixture"}, "123")
		if err != nil || len(rows) != 0 {
			t.Fatal(rows, err)
		}
	})
}
