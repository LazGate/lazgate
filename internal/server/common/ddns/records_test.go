package ddns

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProviderAddressRecords(t *testing.T) {
	for _, kind := range []Provider{Dynv6, Desec, Cloudflare, Timeweb} {
		t.Run(string(kind), func(t *testing.T) {
			writes := []Record{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasSuffix(r.Header.Get("Authorization"), " secret") {
					t.Error("missing credentials")
				}
				if r.Method == "GET" {
					switch kind {
					case Dynv6:
						json.NewEncoder(w).Encode([]any{map[string]any{"name": "silver", "type": "A", "data": "8.8.8.8"}, map[string]any{"name": "unrelated", "type": "A", "data": "1.1.1.1"}})
					case Desec:
						if r.URL.Query().Get("subname") != "silver" {
							t.Error("missing subname")
						}
						json.NewEncoder(w).Encode([]any{map[string]any{"subname": "silver", "type": "AAAA", "records": []string{"2001:4860::1"}}})
					case Cloudflare:
						if r.URL.Query().Get("name") != "silver.harbor.example.com" {
							t.Error("wrong name")
						}
						json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []any{map[string]any{"name": "silver.harbor.example.com", "type": "A", "content": "8.8.8.8", "proxied": false}}})
					case Timeweb:
						if r.URL.Path != "/domains/silver.harbor.example.com/dns-records" {
							t.Error(r.URL.Path)
						}
						json.NewEncoder(w).Encode(map[string]any{"dns_records": []any{map[string]any{"type": "A", "data": map[string]any{"value": "8.8.8.8"}}}})
					}
					return
				}
				if r.Method != "POST" {
					t.Error("unexpected mutation", r.Method)
				}
				if strings.Contains(r.URL.Path, "/subdomains/") {
					w.WriteHeader(409)
					return
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				record := Record{Type: body["type"].(string)}
				switch kind {
				case Dynv6:
					record.Value = body["data"].(string)
					if body["name"] != "silver" {
						t.Error(body)
					}
				case Desec:
					record.Value = body["records"].([]any)[0].(string)
					if body["subname"] != "silver" {
						t.Error(body)
					}
				case Cloudflare:
					record.Value = body["content"].(string)
					if body["proxied"] != false || body["name"] != "silver.harbor.example.com" {
						t.Error(body)
					}
				case Timeweb:
					record.Value = body["value"].(string)
					if body["subdomain"] != "silver.harbor.example.com" {
						t.Error(body)
					}
				}
				writes = append(writes, record)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(201)
				if kind == Cloudflare {
					w.Write([]byte(`{"success":true,"result":{}}`))
				} else {
					w.Write([]byte(`{}`))
				}
			}))
			defer server.Close()
			var provider RecordProvider
			switch kind {
			case Dynv6:
				provider = &Dynv6Client{client: server.Client(), base: server.URL}
			case Desec:
				provider = &DesecClient{client: server.Client(), base: server.URL}
			case Cloudflare:
				provider = &CloudflareClient{client: server.Client(), base: server.URL}
			case Timeweb:
				provider = &TimewebClient{client: server.Client(), base: server.URL}
			}
			e := Entry{Domain: "example.com", Subdomain: "harbor", ZoneID: "42", Token: "secret"}
			if kind == Cloudflare {
				e.ZoneID = ZoneRef(strings.Repeat("a", 32))
			}
			records, err := provider.Records(context.Background(), e, "silver")
			if err != nil || len(records) != 1 {
				t.Fatal(records, err)
			}
			for _, record := range []Record{{"A", "8.8.8.8"}, {"AAAA", "2001:4860::1"}} {
				if err := provider.CreateRecord(context.Background(), e, "silver", record); err != nil {
					t.Fatal(err)
				}
			}
			if len(writes) != 2 || writes[1].Value != "2001:4860::1" {
				t.Fatal(writes)
			}
		})
	}
}
