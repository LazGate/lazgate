package ddns

import (
	"context"
	"errors"
	"fmt"
	"laz/internal/common/domainname"
	"net"
	"net/netip"
	"strings"
	"time"

	"laz/internal/common/util"
)

// Installation contains no provider credentials. It is safe to persist in the operation.
type Installation struct {
	PlanID          util.UUID `json:"plan_id,omitempty"`
	AdoptExisting   bool      `json:"adopt_existing,omitempty"`
	ExpectedRecords []Record  `json:"expected_records,omitempty"`
	EntryID         util.UUID `json:"entry_id"`
	Subdomain       string    `json:"subdomain"`
	IPMode          string    `json:"ip_mode"`
	IPv4            string    `json:"ipv4"`
	IPv6            string    `json:"ipv6"`
}

type Host struct {
	Name    string
	EntryID util.UUID
	NodeID  util.UUID
	IPv4    string
	IPv6    string
	Ready   bool
}
type HostStore interface {
	ReserveDDNSHost(context.Context, Host) (Host, error)
	ReadyDDNSHost(context.Context, Host) error
}
type Record struct{ Type, Value string }
type RecordProvider interface {
	Records(context.Context, Entry, string) ([]Record, error)
	CreateRecord(context.Context, Entry, string, Record) error
}

var ErrOccupied = errors.New("DDNS: имя связано с другой нодой или требует просмотра и подтверждения плана")
var ErrDNSPending = errors.New("DDNS: ожидание распространения DNS-записей")

func PublicIP(value string, v4 bool) bool {
	ip, err := netip.ParseAddr(value)
	if err != nil || ip.Is4() != v4 || ip.Is4In6() || ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, cidr := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "2001:db8::/32"} {
		if netip.MustParsePrefix(cidr).Contains(ip) {
			return false
		}
	}
	return v4 || netip.MustParsePrefix("2000::/3").Contains(ip)
}
func (in *Installation) Validate() error {
	if in == nil {
		return nil
	}
	name, err := domainname.Label(in.Subdomain)
	if err != nil {
		return errors.New("DDNS: некорректный поддомен")
	}
	in.Subdomain = name
	if in.EntryID.IsZero() || !label.MatchString(in.Subdomain) {
		return errors.New("DDNS: выберите запись и укажите корректный поддомен")
	}
	return in.ValidateAddresses()
}

// ValidateAddresses is also used when refreshing addresses without a DNS provider.
func (in *Installation) ValidateAddresses() error {
	if in.IPMode != "dual" && in.IPMode != "v4" && in.IPMode != "v6" {
		return errors.New("DDNS: выберите тип IP")
	}
	for _, family := range []bool{true, false} {
		value := &in.IPv6
		enabled := in.IPMode != "v4"
		if family {
			value = &in.IPv4
			enabled = in.IPMode != "v6"
		}
		*value = strings.TrimSpace(*value)
		if !enabled {
			*value = ""
			continue
		}
		if *value == "auto" {
			continue
		}
		if !PublicIP(*value, family) {
			if family {
				return errors.New("DDNS: укажите публичный IPv4 или auto")
			}
			return errors.New("DDNS: укажите публичный IPv6 или auto")
		}
		ip, _ := netip.ParseAddr(*value)
		*value = ip.String()
	}
	return nil
}
func (s *Service) InstallationName(ctx context.Context, in *Installation) (string, error) {
	if err := in.Validate(); err != nil {
		return "", err
	}
	if in == nil {
		return "", nil
	}
	e, err := s.store.GetDDNS(ctx, in.EntryID)
	if err != nil {
		return "", errors.New("DDNS: выбранная запись не найдена")
	}
	name := in.Subdomain + "." + e.Zone()
	if len(name) > 253 {
		return "", errors.New("DDNS: полное имя поддомена слишком длинное")
	}
	return name, nil
}

// Publish uses the same durable plan executor as edits and removal.
func (s *Service) Publish(ctx context.Context, nodeID util.UUID, in *Installation) error {
	return s.change(ctx, nodeID, in, nil, false)
}
func equalIP(a, b string) bool {
	x, e := netip.ParseAddr(a)
	y, f := netip.ParseAddr(b)
	return e == nil && f == nil && x == y
}

// DNSObservation is independent from provider API confirmation and certificates.
type DNSObservation struct {
	Family   string
	Expected string
	Actual   []string
	Reason   string
}
type DNSPendingError struct {
	Host         string
	Observations []DNSObservation
}

func (e *DNSPendingError) Error() string {
	return fmt.Sprintf("%s: %s; точка проверки: системный резолвер LazGate; ответы: %+v; повторите этап DNS", ErrDNSPending, e.Host, e.Observations)
}
func (e *DNSPendingError) Unwrap() error { return ErrDNSPending }
func WaitDNS(ctx context.Context, host string, in *Installation) error {
	if in == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	observations, matched := ObserveDNS(ctx, net.DefaultResolver, host, in)
	if matched {
		return nil
	}
	return &DNSPendingError{host, observations}
}
func ObserveDNS(ctx context.Context, r Resolver, host string, in *Installation) ([]DNSObservation, bool) {
	out := []DNSObservation{}
	matched := true
	for _, family := range []string{"ip4", "ip6"} {
		want := in.IPv4
		if family == "ip6" {
			want = in.IPv6
		}
		ips, err := r.LookupNetIP(ctx, family, host)
		observation := DNSObservation{Family: family, Expected: want, Actual: []string{}}
		for _, ip := range ips {
			observation.Actual = append(observation.Actual, ip.String())
		}
		var dnsErr *net.DNSError
		missing := errors.As(err, &dnsErr) && dnsErr.IsNotFound
		if err != nil && !missing {
			observation.Reason = "ошибка или таймаут резолвера"
			matched = false
		}
		if want == "" {
			if len(ips) > 0 {
				matched = false
			}
		} else if err != nil || len(ips) != 1 || !equalIP(ips[0].String(), want) {
			matched = false
		}
		out = append(out, observation)
	}
	return out, matched
}

type Resolver interface {
	LookupNetIP(context.Context, string, string) ([]netip.Addr, error)
}

func DNSMatches(ctx context.Context, r Resolver, host string, in *Installation) bool {
	_, ok := ObserveDNS(ctx, r, host, in)
	return ok
}

func sameRecords(left, right []Record) bool {
	if len(left) != len(right) {
		return false
	}
	used := make([]bool, len(right))
	for _, a := range left {
		found := false
		for i, b := range right {
			if !used[i] && a.Type == b.Type && (a.Value == b.Value || (a.Type == "A" || a.Type == "AAAA") && equalIP(a.Value, b.Value)) {
				used[i] = true
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
