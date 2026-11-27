package availability

import (
	"context"
	"errors"
	"fmt"
	"golang.org/x/text/language"
	"net"
	"net/url"
	"strings"
	"time"
)

type Status string

var ErrInvalidTarget = errors.New("Для проверки нужен публичный HTTPS-адрес")

const (
	Available   Status = "available"
	Unavailable Status = "unavailable"
	Partial     Status = "partial"
	Unknown     Status = "unknown"
)

type Probe struct {
	Country    string  `json:"country"`
	City       string  `json:"city"`
	Network    string  `json:"network"`
	ASN        int     `json:"asn"`
	Status     Status  `json:"status"`
	Reason     string  `json:"reason,omitempty"`
	HTTPCode   int     `json:"http_code,omitempty"`
	LatencyMS  float64 `json:"latency_ms,omitempty"`
	TLSValid   *bool   `json:"tls_valid,omitempty"`
	TLSExpires string  `json:"tls_expires,omitempty"`
}
type Period struct {
	Status  Status  `json:"status"`
	FirstMS int64   `json:"first_ms"`
	LastMS  int64   `json:"last_ms"`
	Reason  string  `json:"reason,omitempty"`
	Probes  []Probe `json:"probes"`
}
type Country struct {
	Code     string  `json:"code"`
	Current  *Period `json:"current,omitempty"`
	Previous *Period `json:"previous,omitempty"`
}
type Document struct {
	Target      string    `json:"target"`
	Countries   []Country `json:"countries"`
	StartedMS   int64     `json:"started_ms"`
	ScheduledMS int64     `json:"scheduled_ms"`
	LastMS      int64     `json:"last_ms"`
	ManualMS    int64     `json:"manual_ms"`
	NextMS      int64     `json:"next_ms"`
}
type Snapshot struct {
	Document
	Running       bool  `json:"running"`
	Enabled       bool  `json:"enabled"`
	TargetValid   bool  `json:"target_valid"`
	ManualAfterMS int64 `json:"manual_after_ms"`
}
type Provider interface {
	Countries(context.Context) ([]string, error)
	Measure(context.Context, string, []string) (map[string]Period, error)
}
type Store interface {
	LoadAvailability(context.Context) (Document, error)
	SaveAvailability(context.Context, Document) error
}

func Validate(countries []string, interval int) error {
	if len(countries) > 5 {
		return fmt.Errorf("Можно выбрать не более 5 стран")
	}
	seen := map[string]bool{}
	for _, c := range countries {
		r, e := language.ParseRegion(c)
		if e != nil || len(c) != 2 || !r.IsCountry() || strings.ToUpper(c) != c || seen[c] {
			return fmt.Errorf("Некорректный или повторяющийся код страны")
		}
		seen[c] = true
	}
	if interval != 0 && (interval < 30 || interval > 10080) || len(countries) > 0 && interval == 0 {
		return fmt.Errorf("Интервал проверки: от 30 до 10080 минут")
	}
	return nil
}

// Only the public HTTPS origin is shared, never an admin path, query, or credentials.
func Target(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return "", ErrInvalidTarget
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || net.ParseIP(host) == nil && !strings.Contains(host, ".") {
		return "", ErrInvalidTarget
	}
	if ip := net.ParseIP(host); ip != nil && (!ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
		return "", ErrInvalidTarget
	}
	return "https://" + u.Host + "/", nil
}

func Record(c *Country, p Period, now time.Time) {
	p.FirstMS = now.UnixMilli()
	p.LastMS = p.FirstMS
	if c.Current != nil && c.Current.Status == p.Status {
		p.FirstMS = c.Current.FirstMS
	} else {
		c.Previous = c.Current
	}
	c.Current = &p
}
