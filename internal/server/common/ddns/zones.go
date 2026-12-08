package ddns

import (
	"context"
	"errors"
	"laz/internal/common/domainname"
	"sort"
)

func (c *Dynv6Client) Zones(ctx context.Context, token Token) ([]string, error) {
	var zones []zone
	status, err := c.request(ctx, "GET", "/zones", token, nil, &zones)
	if err != nil {
		return nil, err
	}
	if err = providerStatus(status); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(zones))
	for _, z := range zones {
		names = append(names, z.Name)
	}
	return canonicalZones(names)
}
func (c *DesecClient) Zones(ctx context.Context, token Token) ([]string, error) {
	var zones []struct {
		Name string `json:"name"`
	}
	status, err := requestJSON(ctx, c.client, c.base, "Token", "GET", "/domains/", token, nil, &zones)
	if err != nil {
		return nil, err
	}
	if err = providerStatus(status); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(zones))
	for _, z := range zones {
		names = append(names, z.Name)
	}
	return canonicalZones(names)
}
func canonicalZones(names []string) ([]string, error) {
	unique := map[string]bool{}
	out := []string{}
	for _, name := range names {
		normal, err := domainname.Domain(name)
		if err != nil {
			return nil, errors.New("DDNS: provider returned an invalid zone")
		}
		if !unique[normal] {
			out = append(out, normal)
			unique[normal] = true
		}
	}
	sort.Strings(out)
	return out, nil
}
func (s *Service) Zones(ctx context.Context, provider Provider, token Token) ([]string, error) {
	if err := ValidateToken(token); err != nil {
		return nil, err
	}
	lister, ok := s.providers[provider].(interface {
		Zones(context.Context, Token) ([]string, error)
	})
	if !ok {
		return nil, errors.New("DDNS: existing zones cannot be listed for this provider")
	}
	return lister.Zones(ctx, token)
}
