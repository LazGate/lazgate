package globalping

import (
	"context"
	"encoding/json"
	"laz/internal/server/common/availability"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestMeasurementClassificationAndPrivacy(t *testing.T) {
	for _, tc := range []struct {
		name, first, second string
		want                availability.Status
	}{
		{"available", `{"status":"finished","statusCode":200,"tls":{"authorized":true}}`, `{"status":"finished","statusCode":200,"tls":{"authorized":true}}`, availability.Available},
		{"partial", `{"status":"finished","statusCode":200,"tls":{"authorized":true}}`, `{"status":"failed","failureSource":"target"}`, availability.Partial},
		{"unavailable", `{"status":"failed","failureSource":"target"}`, `{"status":"finished","statusCode":200,"tls":{"authorized":false}}`, availability.Unavailable},
		{"unknown", `{"status":"failed","failureSource":"internal"}`, `{"status":"failed","failureSource":"resolver"}`, availability.Unknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			posts := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/probes":
					w.Write([]byte(`[{"location":{"country":"NL"}},{"location":{"country":"NL","asn":1}},{"location":{"country":"NL","asn":1}},{"location":{"country":"NL","asn":2}}]`))
				case "/limits":
					w.Write([]byte(`{"rateLimit":{"measurements":{"create":{"remaining":250}}}}`))
				case "/measurements":
					posts++
					var body struct {
						Target             string
						Locations          []map[string]any
						MeasurementOptions struct {
							Protocol string
							Request  struct{ Method, Path string }
						}
					}
					if e := json.NewDecoder(r.Body).Decode(&body); e != nil {
						t.Error(e)
					}
					if body.Target != "example.org" || len(body.Locations) != 2 || body.Locations[0]["asn"] != float64(1) || body.Locations[1]["asn"] != float64(2) || body.MeasurementOptions.Request.Path != "/" || body.MeasurementOptions.Request.Method != "HEAD" || body.MeasurementOptions.Protocol != "HTTPS" {
						t.Errorf("unsafe request %+v", body)
					}
					w.Write([]byte(`{"id":"test"}`))
				case "/measurements/test":
					w.Write([]byte(`{"status":"finished","results":[{"probe":{"country":"NL","city":"Amsterdam","network":"Example","asn":1},"result":` + tc.first + `},{"probe":{"country":"NL","city":"Amsterdam","network":"Example","asn":2},"result":` + tc.second + `}]}`))
				default:
					t.Error(r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			c := New()
			c.base = srv.URL
			c.poll = time.Millisecond
			result, e := c.Measure(context.Background(), "https://example.org/private?token=secret", []string{"NL"})
			if e != nil || result["NL"].Status != tc.want || posts != 1 || len(result["NL"].Probes) != 2 || result["NL"].Probes[0].Network != "Example" {
				t.Fatal(result, e, posts)
			}
		})
	}
}
func TestQuotaDoesNotCreateMeasurement(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/probes":
			w.Write([]byte(`[]`))
		case "/limits":
			w.Write([]byte(`{"rateLimit":{"measurements":{"create":{"remaining":0}}}}`))
		default:
			t.Error("unexpected request", r.URL.Path)
		}
	}))
	defer srv.Close()
	c := New()
	c.base = srv.URL
	got, e := c.Measure(context.Background(), "https://example.org", []string{"NL"})
	if e == nil || got["NL"].Reason != "quota" || got["NL"].Status != availability.Unknown {
		t.Fatal(got, e)
	}
}

func TestValidationFailureReportsFieldWithoutEchoingProviderBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		w.Write([]byte(`{"error":{"params":{"locations.0.asn":"private value"}}}`))
	}))
	defer srv.Close()
	c := New()
	c.base = srv.URL
	err := c.request(context.Background(), "POST", "/measurements", nil, nil)
	if err == nil || err.Error() != "Globalping HTTP 400 (POST /measurements): locations.0.asn" {
		t.Fatal(err)
	}
}
