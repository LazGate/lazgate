package ddns

import (
	"context"
	"errors"
	"laz/internal/common/domainname"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"laz/internal/common/util"
)

type Provider string

const (
	Dynv6      Provider = "dynv6"
	Desec      Provider = "desec"
	Cloudflare Provider = "cloudflare"
	Timeweb    Provider = "timeweb"
)

// ZoneRef is an external provider identifier, not an internal UUID.
type ZoneRef string

type Token string

var ErrNotFound = errors.New("DDNS: запись не найдена")
var ErrDuplicate = errors.New("DDNS: эта зона уже подключена")
var ErrDefault = errors.New("DDNS: сначала измените выбор для новых серверов")

type Entry struct {
	ID        util.UUID `json:"id"`
	Name      string    `json:"name"`
	Provider  Provider  `json:"provider"`
	Domain    string    `json:"domain"`
	Subdomain string    `json:"subdomain"`
	ZoneID    ZoneRef   `json:"-"`
	CheckedMS int64     `json:"checked_ms"`
	Token     Token     `json:"-"`
}

func (e Entry) Zone() string {
	if e.Subdomain == "" {
		return e.Domain
	}
	return e.Subdomain + "." + e.Domain
}

type ProviderInfo struct {
	ID             Provider `json:"id"`
	Name           string   `json:"name"`
	Domains        []string `json:"domains"`
	ExistingDomain bool     `json:"existing_domain"`
}

func Providers() []ProviderInfo {
	return []ProviderInfo{
		{ID: Dynv6, Name: "dynv6", Domains: []string{"dynv6.net", "v6.rocks", "v6.army", "v6.navy", "dns.army", "dns.navy"}},
		{ID: Desec, Name: "deSEC (dedyn.io)", Domains: []string{"dedyn.io"}},
		{ID: Cloudflare, Name: "Cloudflare", Domains: []string{}, ExistingDomain: true},
		{ID: Timeweb, Name: "Timeweb Cloud", Domains: []string{}, ExistingDomain: true},
	}
}

func providerInfo(id Provider) (ProviderInfo, bool) {
	for _, p := range Providers() {
		if p.ID == id {
			return p, true
		}
	}
	return ProviderInfo{}, false
}
func validDomain(domain string) bool {
	if len(domain) > 189 || !strings.Contains(domain, ".") {
		return false
	}
	for _, part := range strings.Split(domain, ".") {
		if !label.MatchString(part) {
			return false
		}
	}
	return true
}

var label = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func Validate(e *Entry) error {
	e.Name = strings.TrimSpace(e.Name)
	var err error
	e.Domain, err = domainname.Domain(e.Domain)
	if err != nil {
		return errors.New("DDNS: некорректный домен")
	}
	if e.Subdomain != "" {
		e.Subdomain, err = domainname.Label(e.Subdomain)
	}
	if err != nil {
		return errors.New("DDNS: некорректный поддомен")
	}
	if e.Name == "" || utf8.RuneCountInString(e.Name) > 80 || strings.ContainsAny(e.Name, "\r\n\x00") {
		return errors.New("DDNS: название должно содержать от 1 до 80 символов")
	}
	p, ok := providerInfo(e.Provider)
	if !ok {
		return errors.New("DDNS: провайдер не поддерживается")
	}
	existingZone := e.Subdomain == "" && (e.Provider == Dynv6 || e.Provider == Desec) && validDomain(e.Domain) && !slices.Contains(p.Domains, e.Domain)
	if !existingZone && ((!p.ExistingDomain && !slices.Contains(p.Domains, e.Domain)) || (p.ExistingDomain && !validDomain(e.Domain))) {
		return errors.New("DDNS: выберите домен провайдера")
	}
	if !existingZone && !label.MatchString(e.Subdomain) {
		return errors.New("DDNS: поддомен должен содержать от 1 до 63 латинских букв, цифр или дефисов, без дефиса по краям")
	}
	if e.Provider == Cloudflare && len("_lazgate."+e.Zone()) > 253 {
		return errors.New("DDNS: полное имя поддомена слишком длинное")
	}
	return ValidateToken(e.Token)
}
func ValidateToken(token Token) error {
	if len(token) < 1 || len(token) > 4096 || strings.ContainsAny(string(token), " \r\n\t\x00") {
		return errors.New("DDNS: укажите корректный токен")
	}
	return nil
}

type Store interface {
	ListDDNS(context.Context) ([]Entry, util.UUID, error)
	GetDDNS(context.Context, util.UUID) (Entry, error)
	SaveDDNS(context.Context, Entry, bool) error
	DeleteDDNS(context.Context, util.UUID) error
	SetDefaultDDNS(context.Context, util.UUID) error
}
