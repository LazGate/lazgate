package ddns

import (
	"context"
	"errors"
	"fmt"
	"laz/internal/common/domainname"
	"net/url"
	"strconv"
	"strings"
)

func (c *Dynv6Client) Records(ctx context.Context, e Entry, name string) ([]Record, error) {
	if _, err := strconv.ParseInt(string(e.ZoneID), 10, 64); err != nil {
		return nil, errors.New("DDNS: зона не найдена у провайдера")
	}
	var rows []struct{ Name, Type, Data string }
	status, err := c.request(ctx, "GET", "/zones/"+string(e.ZoneID)+"/records", e.Token, nil, &rows)
	if err != nil {
		return nil, err
	}
	if err = providerStatus(status); err != nil {
		return nil, err
	}
	out := []Record{}
	for _, r := range rows {
		if recordNameMatches(r.Name, name, e.Zone()) {
			out = append(out, Record{r.Type, r.Data})
		}
	}
	return out, nil
}
func (c *Dynv6Client) CreateRecord(ctx context.Context, e Entry, name string, r Record) error {
	status, err := c.request(ctx, "POST", "/zones/"+string(e.ZoneID)+"/records", e.Token, map[string]any{"name": name, "type": r.Type, "data": r.Value}, nil)
	if err != nil {
		return err
	}
	return providerStatus(status)
}

func (c *DesecClient) Records(ctx context.Context, e Entry, name string) ([]Record, error) {
	var rows []struct {
		Subname, Type string
		Records       []string
	}
	status, err := requestJSON(ctx, c.client, c.base, "Token", "GET", "/domains/"+e.Zone()+"/rrsets/?subname="+url.QueryEscape(name), e.Token, nil, &rows)
	if err != nil {
		return nil, err
	}
	if err = providerStatus(status); err != nil {
		return nil, err
	}
	out := []Record{}
	for _, r := range rows {
		if recordNameMatches(r.Subname, name, e.Zone()) {
			for _, v := range r.Records {
				out = append(out, Record{r.Type, v})
			}
		}
	}
	return out, nil
}
func (c *DesecClient) CreateRecord(ctx context.Context, e Entry, name string, r Record) error {
	status, err := requestJSON(ctx, c.client, c.base, "Token", "POST", "/domains/"+e.Zone()+"/rrsets/", e.Token, map[string]any{"subname": name, "type": r.Type, "records": []string{r.Value}, "ttl": 3600}, nil)
	if err != nil {
		return err
	}
	return providerStatus(status)
}

func (c *CloudflareClient) Records(ctx context.Context, e Entry, name string) ([]Record, error) {
	if !cfID.MatchString(string(e.ZoneID)) {
		return nil, errors.New("DDNS: зона не найдена у провайдера")
	}
	fqdn := name + "." + e.Zone()
	out := []Record{}
	for page := 1; page <= 100; page++ {
		r, err := cfRequest[[]struct {
			Name, Type, Content string
			Proxied             bool
		}](ctx, c, e.Token, "GET", fmt.Sprintf("/zones/%s/dns_records?name=%s&per_page=100&page=%d", e.ZoneID, url.QueryEscape(fqdn), page), nil)
		if err != nil {
			return nil, err
		}
		for _, row := range r.Result {
			if recordNameMatches(row.Name, name, e.Zone()) {
				if row.Proxied {
					return nil, ErrOccupied
				}
				out = append(out, Record{row.Type, row.Content})
			}
		}
		if page >= r.Info.TotalPages {
			return out, nil
		}
	}
	return nil, errors.New("DDNS: слишком много DNS-записей")
}
func (c *CloudflareClient) CreateRecord(ctx context.Context, e Entry, name string, r Record) error {
	_, err := cfRequest[cfRecord](ctx, c, e.Token, "POST", "/zones/"+string(e.ZoneID)+"/dns_records", map[string]any{"name": name + "." + e.Zone(), "type": r.Type, "content": r.Value, "ttl": 300, "proxied": false})
	return err
}

func (c *TimewebClient) Records(ctx context.Context, e Entry, name string) ([]Record, error) {
	rows, err := c.listRecords(ctx, e, name)
	if err != nil {
		return nil, err
	}
	out := []Record{}
	for _, r := range rows {
		out = append(out, Record{r.Type, r.Data.Value})
	}
	return out, nil
}
func (c *TimewebClient) CreateRecord(ctx context.Context, e Entry, name string, r Record) error {
	// Timeweb requires the subdomain to exist before records can be added.
	status, err := requestJSON(ctx, c.client, c.base, "Bearer", "POST", "/domains/"+e.Domain+"/subdomains/"+name+"."+e.Subdomain, e.Token, nil, nil, 400, 409)
	if err != nil {
		return err
	}
	if status != 409 && status != 400 {
		if err = providerStatus(status); err != nil {
			return err
		}
	}
	status, err = requestJSON(ctx, c.client, c.base, "Bearer", "POST", "/domains/"+e.Domain+"/dns-records", e.Token, map[string]any{"subdomain": name + "." + e.Zone(), "type": r.Type, "value": r.Value, "ttl": 300}, nil)
	if err != nil {
		return err
	}
	return providerStatus(status)
}

func recordNameMatches(value, name, zone string) bool {
	normalize := func(value string) (string, error) {
		if !strings.Contains(strings.TrimSuffix(strings.TrimSpace(value), "."), ".") {
			return domainname.Label(value)
		}
		return domainname.Domain(value)
	}
	v, err := normalize(value)
	if err != nil {
		return false
	}
	n, err := normalize(name)
	if err != nil {
		return false
	}
	z, err := domainname.Domain(zone)
	return err == nil && (v == n || v == n+"."+z)
}
