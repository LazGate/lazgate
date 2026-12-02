package ddns

import (
	"context"
	"errors"
	"sync"
	"time"

	"laz/internal/common/util"
)

type Registrar interface {
	Connect(context.Context, Entry, bool) (ZoneRef, error)
}
type Service struct {
	store     Store
	providers map[Provider]Registrar
	mu        sync.Mutex
}

func New(st Store) *Service {
	return &Service{store: st, providers: map[Provider]Registrar{Dynv6: NewDynv6(), Desec: NewDesec(), Cloudflare: NewCloudflare(), Timeweb: NewTimeweb()}}
}

func (s *Service) Domains(ctx context.Context, p Provider, token Token) ([]string, error) {
	if err := ValidateToken(token); err != nil {
		return nil, err
	}
	provider, ok := s.providers[p]
	if !ok {
		return nil, errors.New("DDNS: провайдер не поддерживается")
	}
	if lister, ok := provider.(interface {
		Domains(context.Context, Token) ([]string, error)
	}); ok {
		return lister.Domains(ctx, token)
	}
	info, _ := providerInfo(p)
	return info.Domains, nil
}

type Input struct {
	Name      string   `json:"name"`
	Provider  Provider `json:"provider"`
	Domain    string   `json:"domain"`
	Subdomain string   `json:"subdomain"`
	Token     Token    `json:"token"`
}

func (s *Service) Save(ctx context.Context, id util.UUID, in Input) (Entry, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	create := id.IsZero()
	e := Entry{ID: id, Name: in.Name, Provider: in.Provider, Domain: in.Domain, Subdomain: in.Subdomain, Token: in.Token}
	if !create {
		old, err := s.store.GetDDNS(ctx, id)
		if err != nil {
			return Entry{}, err
		}
		if e.Token == "" {
			e.Token = old.Token
		}
		if err := Validate(&e); err != nil {
			return Entry{}, err
		}
		if e.Provider != old.Provider || e.Domain != old.Domain || e.Subdomain != old.Subdomain {
			return Entry{}, errors.New("DDNS: для другого домена или поддомена добавьте новую запись")
		}
		if e.Token == "" {
			e.Token = old.Token
		}
	}
	if err := Validate(&e); err != nil {
		return Entry{}, err
	}
	if create {
		items, _, err := s.store.ListDDNS(ctx)
		if err != nil {
			return Entry{}, err
		}
		if len(items) >= 50 {
			return Entry{}, errors.New("DDNS: можно добавить не более 50 записей")
		}
		for _, item := range items {
			if item.Provider == e.Provider && item.Zone() == e.Zone() {
				return Entry{}, ErrDuplicate
			}
		}
		e.ID = util.New()
	}
	zoneID, err := s.providers[e.Provider].Connect(ctx, e, create && e.Subdomain != "")
	if err != nil {
		return Entry{}, err
	}
	e.ZoneID = zoneID
	e.CheckedMS = time.Now().UnixMilli()
	if err = s.store.SaveDDNS(ctx, e, create); err != nil {
		return Entry{}, err
	}
	e.Token = ""
	return e, nil
}
func (s *Service) Check(ctx context.Context, id util.UUID) (Entry, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.store.GetDDNS(ctx, id)
	if err != nil {
		return Entry{}, err
	}
	p, ok := s.providers[e.Provider]
	if !ok {
		return Entry{}, errors.New("DDNS: провайдер не поддерживается")
	}
	e.ZoneID, err = p.Connect(ctx, e, false)
	if err != nil {
		return Entry{}, err
	}
	e.CheckedMS = time.Now().UnixMilli()
	if err = s.store.SaveDDNS(ctx, e, false); err != nil {
		return Entry{}, err
	}
	e.Token = ""
	return e, nil
}
func (s *Service) Delete(ctx context.Context, id util.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.store.DeleteDDNS(ctx, id)
}
func (s *Service) SetDefault(ctx context.Context, id util.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.store.SetDefaultDDNS(ctx, id)
}
