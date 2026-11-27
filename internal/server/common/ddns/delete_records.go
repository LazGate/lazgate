package ddns

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

type RecordEditor interface {
	RecordProvider
	DeleteRecord(context.Context, Entry, string, Record) error
}

func (c *Dynv6Client) DeleteRecord(ctx context.Context, e Entry, name string, want Record) error {
	var rows []struct {
		ID               int64
		Name, Type, Data string
	}
	status, err := c.request(ctx, "GET", "/zones/"+string(e.ZoneID)+"/records", e.Token, nil, &rows)
	if err != nil {
		return err
	}
	if err = providerStatus(status); err != nil {
		return err
	}
	for _, r := range rows {
		if (r.Name == name || strings.TrimSuffix(r.Name, ".") == name+"."+e.Zone()) && r.Type == want.Type && equalIP(r.Data, want.Value) {
			status, err = c.request(ctx, "DELETE", fmt.Sprintf("/zones/%s/records/%d", e.ZoneID, r.ID), e.Token, nil, nil)
			if err != nil {
				return err
			}
			if status != 404 && status != 204 {
				if err = providerStatus(status); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
func (c *DesecClient) DeleteRecord(ctx context.Context, e Entry, name string, want Record) error {
	records, err := c.Records(ctx, e, name)
	if err != nil {
		return err
	}
	found := false
	for _, r := range records {
		if r.Type == want.Type {
			if !equalIP(r.Value, want.Value) {
				return ErrOccupied
			}
			found = true
		}
	}
	if !found {
		return nil
	}
	status, err := requestJSON(ctx, c.client, c.base, "Token", "DELETE", "/domains/"+e.Zone()+"/rrsets/"+url.PathEscape(name)+"/"+want.Type+"/", e.Token, nil, nil)
	if err != nil {
		return err
	}
	if status == 404 || status == 204 {
		return nil
	}
	return providerStatus(status)
}
func (c *CloudflareClient) DeleteRecord(ctx context.Context, e Entry, name string, want Record) error {
	fqdn := name + "." + e.Zone()
	// The service has already rejected foreign records; obtain IDs for exact matches.
	r, err := cfRequest[[]struct {
		ID, Name, Type, Content string
		Proxied                 bool
	}](ctx, c, e.Token, "GET", "/zones/"+string(e.ZoneID)+"/dns_records?name="+url.QueryEscape(fqdn)+"&per_page=100", nil)
	if err != nil {
		return err
	}
	for _, row := range r.Result {
		if row.Name == fqdn && row.Type == want.Type && equalIP(row.Content, want.Value) {
			if row.Proxied || !cfID.MatchString(row.ID) {
				return ErrOccupied
			}
			_, err = cfRequest[cfRecord](ctx, c, e.Token, "DELETE", "/zones/"+string(e.ZoneID)+"/dns_records/"+row.ID, nil)
			if err != nil {
				return err
			}
		}
	}
	return nil
}
func (c *TimewebClient) DeleteRecord(ctx context.Context, e Entry, name string, want Record) error {
	fqdn := name + "." + e.Zone()
	var response struct {
		DNSRecords []struct {
			ID   int64
			Type string
			Data struct{ Value string }
		} `json:"dns_records"`
	}
	status, err := requestJSON(ctx, c.client, c.base, "Bearer", "GET", "/domains/"+fqdn+"/dns-records", e.Token, nil, &response)
	if err != nil {
		return err
	}
	if status == 404 {
		return nil
	}
	if err = providerStatus(status); err != nil {
		return err
	}
	for _, row := range response.DNSRecords {
		if row.Type == want.Type && equalIP(row.Data.Value, want.Value) {
			status, err = requestJSON(ctx, c.client, c.base, "Bearer", "DELETE", fmt.Sprintf("/domains/%s/dns-records/%d", fqdn, row.ID), e.Token, nil, nil)
			if err != nil {
				return err
			}
			if status != 404 && status != 204 {
				if err = providerStatus(status); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
