package globalping

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"laz/internal/server/common/availability"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"sync"
	"time"
)

type Client struct {
	mu     sync.Mutex
	probes []probe
	cached time.Time
	http   *http.Client
	base   string
	poll   time.Duration
}

// /probes nests the location, while measurement results expose it directly.
type probe struct {
	Location location `json:"location"`
}
type location struct {
	Country string `json:"country"`
	City    string `json:"city"`
	ASN     int    `json:"asn"`
	Network string `json:"network"`
}

func New() *Client {
	return &Client{http: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, base: "https://api.globalping.io/v1", poll: 2 * time.Second}
}
func (c *Client) request(ctx context.Context, method, path string, input, output any) error {
	var body io.Reader
	if input != nil {
		raw, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "LazGate availability monitor")
	req.Header.Set("Accept", "application/json")
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("Globalping request failed: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		if res.StatusCode == http.StatusBadRequest {
			var response struct {
				Error struct {
					Params map[string]string `json:"params"`
				} `json:"error"`
			}
			if json.NewDecoder(io.LimitReader(res.Body, 16384)).Decode(&response) == nil {
				var keys []string
				for key := range response.Error.Params {
					if parameterName.MatchString(key) {
						keys = append(keys, key)
					}
				}
				if len(keys) > 0 {
					sort.Strings(keys)
					return fmt.Errorf("Globalping HTTP 400 (%s %s): %s", method, path, keys[0])
				}
			}
		}
		return fmt.Errorf("Globalping HTTP %d", res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(output)
}
func (c *Client) online(ctx context.Context) ([]probe, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.cached) < 15*time.Minute {
		return append([]probe(nil), c.probes...), nil
	}
	var p []probe
	if err := c.request(ctx, "GET", "/probes", nil, &p); err != nil {
		return nil, err
	}
	c.probes = p
	c.cached = time.Now()
	return append([]probe(nil), p...), nil
}
func (c *Client) Countries(ctx context.Context) ([]string, error) {
	probes, err := c.online(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, p := range probes {
		if p.Location.ASN > 0 && availability.Validate([]string{p.Location.Country}, 30) == nil {
			seen[p.Location.Country] = true
		}
	}
	out := []string{}
	for code := range seen {
		out = append(out, code)
	}
	sort.Strings(out)
	return out, nil
}

type measurement struct {
	Status  string `json:"status"`
	Results []struct {
		Probe  location `json:"probe"`
		Result struct {
			Status        string `json:"status"`
			FailureSource string `json:"failureSource"`
			StatusCode    int    `json:"statusCode"`
			Timings       struct {
				Total float64 `json:"total"`
			} `json:"timings"`
			TLS *struct {
				Authorized bool   `json:"authorized"`
				ExpiresAt  string `json:"expiresAt"`
			} `json:"tls"`
		} `json:"result"`
	} `json:"results"`
}

var parameterName = regexp.MustCompile(`^[a-zA-Z0-9_.]{1,80}$`)
var measurementID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func (c *Client) Measure(ctx context.Context, target string, countries []string) (map[string]availability.Period, error) {
	out := map[string]availability.Period{}
	unknown := func(reason string) {
		for _, code := range countries {
			out[code] = availability.Period{Status: availability.Unknown, Reason: reason, Probes: []availability.Probe{}}
		}
	}
	unknown("provider_unavailable")
	normalized, err := availability.Target(target)
	if err != nil {
		return out, err
	}
	u, _ := url.Parse(normalized)
	probes, err := c.online(ctx)
	if err != nil {
		return out, err
	}
	var limits struct {
		RateLimit struct {
			Measurements struct {
				Create struct {
					Remaining int `json:"remaining"`
				} `json:"create"`
			} `json:"measurements"`
		} `json:"rateLimit"`
	}
	if err = c.request(ctx, "GET", "/limits", nil, &limits); err != nil {
		return out, err
	}
	if limits.RateLimit.Measurements.Create.Remaining < len(countries)*3 {
		unknown("quota")
		return out, fmt.Errorf("Globalping quota exhausted")
	}
	var firstErr error
	for _, code := range countries {
		locations := []map[string]any{}
		seen := map[int]bool{}
		for _, p := range probes {
			if p.Location.Country == code && p.Location.ASN > 0 && !seen[p.Location.ASN] {
				seen[p.Location.ASN] = true
				locations = append(locations, map[string]any{"country": code, "asn": p.Location.ASN, "limit": 1})
				if len(locations) == 3 {
					break
				}
			}
		}
		if len(locations) == 0 {
			out[code] = availability.Period{Status: availability.Unknown, Reason: "no_probes", Probes: []availability.Probe{}}
			continue
		}
		options := map[string]any{"protocol": "HTTPS", "request": map[string]any{"method": "HEAD", "path": "/"}}
		if u.Port() != "" {
			port, e := strconv.Atoi(u.Port())
			if e != nil || port < 1 || port > 65535 {
				return out, fmt.Errorf("invalid public HTTPS port")
			}
			options["port"] = port
		}
		input := map[string]any{"type": "http", "target": u.Hostname(), "locations": locations, "measurementOptions": options}
		var created struct {
			ID string `json:"id"`
		}
		if err = c.request(ctx, "POST", "/measurements", input, &created); err != nil {
			firstErr = err
			continue
		}
		if !measurementID.MatchString(created.ID) {
			firstErr = fmt.Errorf("invalid Globalping measurement ID")
			continue
		}
		var result measurement
		for {
			err = c.request(ctx, "GET", "/measurements/"+created.ID, nil, &result)
			if err != nil || result.Status != "in-progress" {
				break
			}
			timer := time.NewTimer(c.poll)
			select {
			case <-ctx.Done():
				timer.Stop()
				err = ctx.Err()
			case <-timer.C:
			}
			if err != nil {
				break
			}
		}
		if err != nil {
			firstErr = err
			continue
		}
		period := availability.Period{Status: availability.Unknown, Probes: []availability.Probe{}}
		good, bad, missing := 0, 0, 0
		for _, r := range result.Results {
			if r.Probe.Country != code {
				continue
			}
			p := availability.Probe{Country: code, City: r.Probe.City, Network: r.Probe.Network, ASN: r.Probe.ASN, Status: availability.Unknown, Reason: "probe_unavailable"}
			if r.Result.Status == "finished" {
				p.HTTPCode = r.Result.StatusCode
				p.LatencyMS = r.Result.Timings.Total
				if r.Result.TLS != nil {
					valid := r.Result.TLS.Authorized
					p.TLSValid = &valid
					p.TLSExpires = r.Result.TLS.ExpiresAt
				}
				switch {
				case r.Result.TLS == nil:
					p.Reason = "tls_unknown"
				case !r.Result.TLS.Authorized:
					p.Status = availability.Unavailable
					p.Reason = "tls_invalid"
				case p.HTTPCode >= 200 && p.HTTPCode < 400:
					p.Status = availability.Available
					p.Reason = ""
				default:
					p.Status = availability.Unavailable
					p.Reason = "http_error"
				}
			} else if r.Result.Status == "failed" {
				switch r.Result.FailureSource {
				case "target":
					p.Status = availability.Unavailable
					p.Reason = "connection_failed"
				case "resolver":
					p.Reason = "dns_error"
				default:
					p.Reason = "probe_unavailable"
				}
			}
			switch p.Status {
			case availability.Available:
				good++
			case availability.Unavailable:
				bad++
			default:
				missing++
			}
			period.Probes = append(period.Probes, p)
		}
		if len(period.Probes) < len(locations) {
			missing++
		}
		switch {
		case good > 0 && bad > 0:
			period.Status = availability.Partial
		case missing > 0:
			period.Status = availability.Unknown
			period.Reason = "incomplete"
		case good > 0:
			period.Status = availability.Available
		case bad > 0:
			period.Status = availability.Unavailable
		default:
			period.Reason = "no_probes"
		}
		out[code] = period
	}
	return out, firstErr
}
