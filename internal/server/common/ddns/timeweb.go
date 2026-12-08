package ddns

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
)

type TimewebClient struct {
	client *http.Client
	base   string
}

func NewTimeweb() *TimewebClient {
	return &TimewebClient{client: newProviderHTTPClient(), base: "https://api.timeweb.cloud/api/v1"}
}

type twSubdomain struct {
	ID   int64  `json:"id"`
	FQDN string `json:"fqdn"`
}
type twDomain struct {
	ID         int64         `json:"id"`
	FQDN       string        `json:"fqdn"`
	Technical  bool          `json:"is_technical"`
	Subdomains []twSubdomain `json:"subdomains"`
}

func (c *TimewebClient) request(ctx context.Context, token Token, method, path string, result any) error {
	status, err := requestJSON(ctx, c.client, c.base, "Bearer", method, path, token, nil, result)
	if err != nil {
		return err
	}
	return providerStatus(status)
}
func (c *TimewebClient) Domains(ctx context.Context, token Token) ([]string, error) {
	names := []string{}
	for offset := 0; offset < 10000; offset += 100 {
		var r struct {
			Domains []twDomain `json:"domains"`
			Meta    struct {
				Total int `json:"total"`
			} `json:"meta"`
		}
		if err := c.request(ctx, token, "GET", fmt.Sprintf("/domains?limit=100&offset=%d", offset), &r); err != nil {
			return nil, err
		}
		for _, d := range r.Domains {
			if !d.Technical && validDomain(d.FQDN) {
				names = append(names, d.FQDN)
			}
		}
		if offset+len(r.Domains) >= r.Meta.Total || len(r.Domains) == 0 {
			sort.Strings(names)
			return names, nil
		}
	}
	return nil, errors.New("DDNS: слишком много доменов. Ограничьте область доступа токена")
}
func (c *TimewebClient) Connect(ctx context.Context, e Entry, create bool) (ZoneRef, error) {
	lookup := func() (ZoneRef, error) {
		var r struct {
			Domain twDomain `json:"domain"`
		}
		if err := c.request(ctx, e.Token, "GET", "/domains/"+e.Domain, &r); err != nil {
			return "", err
		}
		if r.Domain.FQDN != e.Domain || r.Domain.Technical || r.Domain.ID <= 0 {
			return "", errors.New("DDNS: домен не найден или DNS ещё не подключён к провайдеру")
		}
		for _, sub := range r.Domain.Subdomains {
			if sub.FQDN == e.Zone() && sub.ID > 0 {
				return ZoneRef(strconv.FormatInt(sub.ID, 10)), nil
			}
		}
		return "", nil
	}
	id, err := lookup()
	if err != nil {
		return "", err
	}
	if id != "" {
		return id, nil
	}
	if !create {
		return "", errors.New("DDNS: поддомен не найден у провайдера")
	}
	var r struct {
		Subdomain twSubdomain `json:"subdomain"`
	}
	createErr := c.request(ctx, e.Token, "POST", "/domains/"+e.Domain+"/subdomains/"+e.Subdomain, &r)
	if createErr == nil && r.Subdomain.FQDN == e.Zone() && r.Subdomain.ID > 0 {
		return ZoneRef(strconv.FormatInt(r.Subdomain.ID, 10)), nil
	}
	id, err = lookup()
	if err == nil && id != "" {
		return id, nil
	}
	if createErr != nil {
		return "", createErr
	}
	if err != nil {
		return "", err
	}
	return "", errors.New("DDNS: провайдер вернул некорректный ответ")
}
