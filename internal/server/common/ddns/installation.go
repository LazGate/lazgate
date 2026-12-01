package ddns

import (
	"context"
	"errors"
	"laz/internal/common/domainname"
	"net"
	"net/netip"
	"strings"
	"time"

	"laz/internal/common/util"
)

// Installation contains no provider credentials. It is safe to persist in the operation.
type Installation struct {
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

var ErrOccupied = errors.New("DDNS: имя уже занято. Выберите другой поддомен")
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

// Publish adopts only explicitly selected, unchanged, matching records. Ready is persisted before the first write,
// allowing a replay to recognize an exact subset of its own desired records.
func (s *Service) Publish(ctx context.Context, nodeID util.UUID, in *Installation) error {
	if in == nil {
		return nil
	}
	if nodeID.IsZero() {
		return errors.New("DDNS: не указан сервер для DNS-записей")
	}
	name, err := s.InstallationName(ctx, in)
	if err != nil {
		return err
	}
	if in.IPv4 == "auto" || in.IPv6 == "auto" {
		return errors.New("DDNS: публичные адреса ещё не определены")
	}
	hs, ok := s.store.(HostStore)
	if !ok {
		return errors.New("DDNS: хранилище адресов недоступно")
	}
	host, err := hs.ReserveDDNSHost(ctx, Host{Name: name, EntryID: in.EntryID, NodeID: nodeID, IPv4: in.IPv4, IPv6: in.IPv6})
	if err != nil {
		return err
	}
	e, err := s.store.GetDDNS(ctx, in.EntryID)
	if err != nil {
		return errors.New("DDNS: выбранная запись не найдена")
	}
	provider, ok := s.providers[e.Provider].(RecordProvider)
	if !ok {
		return errors.New("DDNS: провайдер не поддерживается")
	}
	records, err := provider.Records(ctx, e, in.Subdomain)
	if err != nil {
		return err
	}
	desired := []Record{}
	if in.IPv4 != "" {
		desired = append(desired, Record{"A", in.IPv4})
	}
	if in.IPv6 != "" {
		desired = append(desired, Record{"AAAA", in.IPv6})
	}
	if !host.Ready {
		if len(records) > 0 && (!in.AdoptExisting || !sameRecords(records, in.ExpectedRecords)) {
			return ErrOccupied
		}
		// Adoption is limited to already matching A/AAAA data. No external
		// record is deleted or overwritten, even with explicit adoption.
		for _, record := range records {
			matched := false
			for _, want := range desired {
				if record.Type == want.Type && equalIP(record.Value, want.Value) {
					matched = true
					break
				}
			}
			if !matched {
				return ErrOccupied
			}
		}
		if err = hs.ReadyDDNSHost(ctx, host); err != nil {
			return err
		}
	}
	seen := map[string]bool{}
	for _, r := range records {
		matched := false
		for _, want := range desired {
			if r.Type == want.Type && equalIP(r.Value, want.Value) && !seen[r.Type] {
				matched = true
				seen[r.Type] = true
				break
			}
		}
		if !matched {
			return ErrOccupied
		}
	}
	for _, r := range desired {
		if !seen[r.Type] {
			if err = provider.CreateRecord(ctx, e, in.Subdomain, r); err != nil {
				return err
			}
		}
	}
	actual, err := provider.Records(ctx, e, in.Subdomain)
	if err != nil {
		return err
	}
	if len(actual) != len(desired) {
		return ErrOccupied
	}
	for _, want := range desired {
		count := 0
		for _, r := range actual {
			if want.Type == r.Type && equalIP(want.Value, r.Value) {
				count++
			}
		}
		if count != 1 {
			return ErrOccupied
		}
	}
	return nil
}
func equalIP(a, b string) bool {
	x, e := netip.ParseAddr(a)
	y, f := netip.ParseAddr(b)
	return e == nil && f == nil && x == y
}

func WaitDNS(ctx context.Context, host string, in *Installation) error {
	if in == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if DNSMatches(ctx, net.DefaultResolver, host, in) {
		return nil
	}
	return ErrDNSPending
}

type Resolver interface {
	LookupNetIP(context.Context, string, string) ([]netip.Addr, error)
}

func DNSMatches(ctx context.Context, r Resolver, host string, in *Installation) bool {
	for _, family := range []string{"ip4", "ip6"} {
		want := in.IPv4
		if family == "ip6" {
			want = in.IPv6
		}
		ips, err := r.LookupNetIP(ctx, family, host)
		if want == "" {
			var dnsErr *net.DNSError
			if err != nil && !(errors.As(err, &dnsErr) && dnsErr.IsNotFound) {
				return false
			}
			if len(ips) > 0 {
				return false
			}
			continue
		}
		if err != nil || len(ips) != 1 || !equalIP(ips[0].String(), want) {
			return false
		}
	}
	return true
}

func sameRecords(left, right []Record) bool {
	if len(left) != len(right) {
		return false
	}
	used := make([]bool, len(right))
	for _, a := range left {
		found := false
		for i, b := range right {
			if !used[i] && a.Type == b.Type && a.Value == b.Value {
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
