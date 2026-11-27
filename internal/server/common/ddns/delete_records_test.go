package ddns

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProviderDeleteExactRecord(t *testing.T) {
	for _, kind := range []Provider{Dynv6, Desec, Cloudflare, Timeweb} {
		t.Run(string(kind), func(t *testing.T) {
			deletes := 0
			zone := strings.Repeat("a", 32)
			record := strings.Repeat("b", 32)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" {
					switch kind {
					case Dynv6:
						fmt.Fprint(w, `[{"id":42,"name":"silver","type":"A","data":"8.8.8.8"},{"id":43,"name":"another","type":"A","data":"8.8.8.8"}]`)
					case Desec:
						fmt.Fprint(w, `[{"subname":"silver","type":"A","records":["8.8.8.8"]}]`)
					case Cloudflare:
						fmt.Fprintf(w, `{"success":true,"result":[{"id":"%s","name":"silver.harbor.example.com","type":"A","content":"8.8.8.8","proxied":false}]}`, record)
					case Timeweb:
						fmt.Fprint(w, `{"dns_records":[{"id":42,"type":"A","data":{"value":"8.8.8.8"}},{"id":43,"type":"TXT","data":{"value":"unrelated"}}]}`)
					}
					return
				}
				if r.Method != "DELETE" {
					t.Error("unexpected method", r.Method)
				}
				expected := map[Provider]string{Dynv6: "/zones/42/records/42", Desec: "/domains/harbor.example.com/rrsets/silver/A/", Cloudflare: "/zones/" + zone + "/dns_records/" + record, Timeweb: "/domains/silver.harbor.example.com/dns-records/42"}[kind]
				if r.URL.Path != expected {
					t.Error("wrong record", r.URL.Path)
				}
				deletes++
				if kind == Cloudflare {
					fmt.Fprint(w, `{"success":true,"result":{}}`)
				} else {
					w.WriteHeader(204)
				}
			}))
			defer server.Close()
			var p RecordEditor
			switch kind {
			case Dynv6:
				p = &Dynv6Client{client: server.Client(), base: server.URL}
			case Desec:
				p = &DesecClient{client: server.Client(), base: server.URL}
			case Cloudflare:
				p = &CloudflareClient{client: server.Client(), base: server.URL}
			case Timeweb:
				p = &TimewebClient{client: server.Client(), base: server.URL}
			}
			e := Entry{Domain: "example.com", Subdomain: "harbor", ZoneID: "42", Token: "secret"}
			if kind == Cloudflare {
				e.ZoneID = ZoneRef(zone)
			}
			if err := p.DeleteRecord(context.Background(), e, "silver", Record{"A", "8.8.8.8"}); err != nil || deletes != 1 {
				t.Fatal(deletes, err)
			}
		})
	}
}
