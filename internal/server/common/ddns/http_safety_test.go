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
	"time"
)

func TestPaginationCompletenessAndOrigin(t *testing.T) {
	for _, mode := range []string{"success", "later-error", "foreign", "cycle", "first"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			var base string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.URL.RawQuery == "" {
					switch mode {
					case "foreign":
						w.Header().Set("Link", `<https://foreign.invalid/zones?p=2>; rel="next"`)
					case "cycle":
						w.Header().Set("Link", `<`+base+`/zones>; rel="next"`)
					case "first":
						w.Header().Set("Link", `<`+base+`/zones?p=1>; rel="first"`)
						w.WriteHeader(400)
						return
					default:
						w.Header().Set("Link", `<`+base+`/zones?p=2>; rel="next"`)
					}
					fmt.Fprint(w, `[{"id":1,"name":"one.example"}]`)
					return
				}
				if mode == "later-error" {
					w.WriteHeader(503)
					fmt.Fprint(w, "fixture-token")
					return
				}
				fmt.Fprint(w, `[{"id":2,"name":"two.example"}]`)
			}))
			defer server.Close()
			base = server.URL
			c := NewDynv6()
			c.base = base
			zones, err := c.Zones(context.Background(), "fixture-token")
			if mode == "success" {
				if err != nil || len(zones) != 2 || calls != 2 {
					t.Fatal(zones, err, calls)
				}
			} else if mode == "first" {
				if err != nil || len(zones) != 1 {
					t.Fatal(zones, err)
				}
			} else {
				if err == nil || len(zones) != 0 {
					t.Fatal("incomplete list accepted", zones, err)
				}
			}
		})
	}
}
func TestHTTPStatusRetryAfterAndSecrets(t *testing.T) {
	for _, code := range []int{401, 403, 404, 409, 429, 500, 503} {
		for _, header := range []string{"120", time.Now().Add(time.Hour).UTC().Format(http.TimeFormat), ""} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", header)
				w.WriteHeader(code)
				fmt.Fprint(w, `{"token":"fixture-token"}`)
			}))
			c := NewDynv6()
			c.base = srv.URL
			observed := 0
			ctx := WithObserver(context.Background(), func(context.Context, string, string, string) (func(int, error) error, error) {
				return func(status int, err error) error { observed = status; return nil }, nil
			})
			status, err := c.request(ctx, "GET", "/zones", "fixture-token", nil, nil)
			srv.Close()
			if err == nil {
				err = providerStatus(status)
			}
			var detail *ProviderError
			if !errors.As(err, &detail) || detail.Status != code || observed != code || strings.Contains(err.Error(), "fixture-token") {
				t.Fatal(status, observed, err)
			}
			if code == 429 && ((header != "") != (!detail.RetryAt.IsZero())) {
				t.Fatal("lost retry after", detail)
			}
		}
	}
}
func TestMalformedResponseRetainsHTTPStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "not-json") }))
	defer srv.Close()
	c := NewDynv6()
	c.base = srv.URL
	var result []zone
	status, err := c.request(context.Background(), "GET", "/zones", "fixture", nil, &result)
	if err == nil || status != 200 {
		t.Fatal(status, err)
	}
}
func TestZoneDirectLookupWithoutListPermission(t *testing.T) {
	for _, kind := range []Provider{Dynv6, Desec} {
		t.Run(string(kind), func(t *testing.T) {
			writes := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" {
					writes++
				}
				if r.URL.Path == "/zones" || r.URL.Path == "/domains/" {
					w.WriteHeader(403)
					return
				}
				fmt.Fprint(w, `{"name":"owned.example","id":42}`)
			}))
			defer srv.Close()
			var client Registrar
			if kind == Dynv6 {
				c := NewDynv6()
				c.base = srv.URL
				client = c
			} else {
				c := NewDesec()
				c.base = srv.URL
				client = c
			}
			_, err := client.(interface {
				Zones(context.Context, Token) ([]string, error)
			}).Zones(context.Background(), "fixture")
			if err == nil {
				t.Fatal("listing allowed")
			}
			if _, err = client.Connect(context.Background(), Entry{Domain: "owned.example", Token: "fixture"}, false); err != nil || writes != 0 {
				t.Fatal(err, writes)
			}
		})
	}
}

func TestDesecReplaceRRSetPreservesTTLAndChecksSiblings(t *testing.T) {
	for _, foreign := range []bool{false, true} {
		writes := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "GET" {
				values := `"1.1.1.1","9.9.9.9"`
				if foreign {
					values += `,"4.4.4.4"`
				}
				fmt.Fprintf(w, `{"ttl":7200,"records":[%s]}`, values)
				return
			}
			writes++
			if r.Method != "PUT" {
				t.Error("not an atomic RRset update", r.Method)
			}
			var body struct {
				TTL     int
				Records []string
			}
			json.NewDecoder(r.Body).Decode(&body)
			if body.TTL != 7200 || len(body.Records) != 1 || body.Records[0] != "8.8.8.8" {
				t.Error(body)
			}
			fmt.Fprint(w, `{}`)
		}))
		c := NewDesec()
		c.base = srv.URL
		err := c.ReplaceRRSet(context.Background(), Entry{Domain: "owned.example", Token: "fixture"}, "vpn", []Record{{"A", "1.1.1.1"}, {"A", "9.9.9.9"}}, []Record{{"A", "8.8.8.8"}})
		srv.Close()
		if foreign {
			if !errors.Is(err, ErrPlanChanged) || writes != 0 {
				t.Fatal(err, writes)
			}
		} else if err != nil || writes != 1 {
			t.Fatal(err, writes)
		}
	}
}
func TestDynv6UpdateUsesPatch(t *testing.T) {
	writes := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			fmt.Fprint(w, `[{"id":42,"name":"vpn","type":"A","data":"1.1.1.1"}]`)
			return
		}
		writes++
		if r.Method != "PATCH" || r.URL.Path != "/zones/17/records/42" {
			t.Error(r.Method, r.URL.Path)
		}
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		if len(body) != 1 || body["data"] != "8.8.8.8" {
			t.Error(body)
		}
		fmt.Fprint(w, `{}`)
	}))
	defer srv.Close()
	c := NewDynv6()
	c.base = srv.URL
	if err := c.UpdateRecord(context.Background(), Entry{ZoneID: "17", Domain: "owned.example", Token: "fixture"}, "vpn", Record{"A", "1.1.1.1"}, Record{"A", "8.8.8.8"}); err != nil || writes != 1 {
		t.Fatal(err, writes)
	}
}

func TestTimewebRecordPagination(t *testing.T) {
	for _, broken := range []bool{false, true} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("offset") == "0" {
				fmt.Fprint(w, `{"dns_records":[{"id":1,"type":"A","data":{"value":"1.1.1.1"}}],"meta":{"total":2}}`)
				return
			}
			if broken {
				w.WriteHeader(403)
				return
			}
			fmt.Fprint(w, `{"dns_records":[{"id":2,"type":"AAAA","data":{"value":"2001:4860::1"}}],"meta":{"total":2}}`)
		}))
		c := NewTimeweb()
		c.base = srv.URL
		rows, err := c.Records(context.Background(), Entry{Domain: "example.com", Token: "fixture"}, "vpn")
		srv.Close()
		if broken {
			if err == nil || len(rows) != 0 {
				t.Fatal("partial list accepted", rows, err)
			}
		} else if err != nil || len(rows) != 2 {
			t.Fatal(rows, err)
		}
	}
}
func TestCloudflareDeletionReadsAllPagesBeforeWriting(t *testing.T) {
	for _, broken := range []bool{false, true} {
		writes := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "DELETE" {
				writes++
				fmt.Fprint(w, `{"success":true}`)
				return
			}
			if r.URL.Query().Get("page") == "1" {
				fmt.Fprint(w, `{"success":true,"result":[{"id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","name":"vpn.example.com","type":"A","content":"1.1.1.1"}],"result_info":{"total_pages":2}}`)
				return
			}
			if broken {
				w.WriteHeader(503)
				return
			}
			fmt.Fprint(w, `{"success":true,"result":[],"result_info":{"total_pages":2}}`)
		}))
		c := NewCloudflare()
		c.base = srv.URL
		err := c.DeleteRecord(context.Background(), Entry{ZoneID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Domain: "example.com", Token: "fixture"}, "vpn", Record{"A", "1.1.1.1"})
		srv.Close()
		if broken {
			if err == nil || writes != 0 {
				t.Fatal("wrote after partial read", err, writes)
			}
		} else if err != nil || writes != 1 {
			t.Fatal(err, writes)
		}
	}
}

func TestCloudflareAndTimewebUpdatePreserveUnchangedProperties(t *testing.T) {
	for _, kind := range []Provider{Cloudflare, Timeweb} {
		t.Run(string(kind), func(t *testing.T) {
			patches := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" {
					if kind == Cloudflare {
						fmt.Fprint(w, `{"success":true,"result":[{"id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","name":"VPN.Example.COM.","type":"A","content":"1.1.1.1","ttl":7200}],"result_info":{"total_pages":1}}`)
					} else {
						fmt.Fprint(w, `{"dns_records":[{"id":42,"type":"A","data":{"value":"1.1.1.1"},"ttl":7200}],"meta":{"total":1}}`)
					}
					return
				}
				if r.Method != "PATCH" {
					t.Error("unexpected destructive request", r.Method)
				}
				patches++
				var body map[string]any
				json.NewDecoder(r.Body).Decode(&body)
				if _, ok := body["ttl"]; ok {
					t.Error("TTL overwritten")
				}
				if _, ok := body["priority"]; ok {
					t.Error("priority overwritten")
				}
				if kind == Cloudflare {
					if body["content"] != "8.8.8.8" {
						t.Error(body)
					}
					fmt.Fprint(w, `{"success":true}`)
				} else {
					if body["type"] != "A" || body["value"] != "8.8.8.8" {
						t.Error(body)
					}
					fmt.Fprint(w, `{}`)
				}
			}))
			defer srv.Close()
			var c RecordUpdater
			if kind == Cloudflare {
				client := NewCloudflare()
				client.base = srv.URL
				c = client
			} else {
				client := NewTimeweb()
				client.base = srv.URL
				c = client
			}
			err := c.UpdateRecord(context.Background(), Entry{ZoneID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Domain: "example.com", Token: "fixture"}, "vpn", Record{"A", "1.1.1.1"}, Record{"A", "8.8.8.8"})
			if err != nil || patches != 1 {
				t.Fatal(err, patches)
			}
		})
	}
}
