package ddns

import (
	"context"
	"fmt"
	"net/url"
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
		if recordNameMatches(r.Name, name, e.Zone()) && r.Type == want.Type && equalIP(r.Data, want.Value) {
			status, err = c.request(ctx, "DELETE", fmt.Sprintf("/zones/%s/records/%d", e.ZoneID, r.ID), e.Token, nil, nil, 404)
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
	status, err := requestJSON(ctx, c.client, c.base, "Token", "DELETE", "/domains/"+e.Zone()+"/rrsets/"+url.PathEscape(name)+"/"+want.Type+"/", e.Token, nil, nil, 404)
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
	// Gather every page before mutation; page offsets shift when records are deleted.
	ids := []string{}
	for page := 1; page <= 100; page++ {
		rows, err := cfRequest[[]struct {
			ID, Name, Type, Content string
			Proxied                 bool
		}](ctx, c, e.Token, "GET", fmt.Sprintf("/zones/%s/dns_records?name=%s&per_page=100&page=%d", e.ZoneID, url.QueryEscape(fqdn), page), nil)
		if err != nil {
			return err
		}
		for _, row := range rows.Result {
			if recordNameMatches(row.Name, name, e.Zone()) && row.Type == want.Type && equalIP(row.Content, want.Value) {
				if row.Proxied || !cfID.MatchString(row.ID) {
					return ErrOccupied
				}
				ids = append(ids, row.ID)
			}
		}
		if page >= rows.Info.TotalPages {
			break
		}
		if page == 100 {
			return fmt.Errorf("DDNS: слишком много страниц записей")
		}
	}
	for _, id := range ids {
		if _, err := cfRequest[cfRecord](ctx, c, e.Token, "DELETE", "/zones/"+string(e.ZoneID)+"/dns_records/"+id, nil); err != nil {
			return err
		}
	}
	return nil
}
func (c *TimewebClient) DeleteRecord(ctx context.Context, e Entry, name string, want Record) error {
	fqdn := name + "." + e.Zone()
	rows, err := c.listRecords(ctx, e, name)
	if err != nil {
		return err
	}
	var status int
	for _, row := range rows {
		if row.Type == want.Type && equalIP(row.Data.Value, want.Value) {
			status, err = requestJSON(ctx, c.client, c.base, "Bearer", "DELETE", fmt.Sprintf("/domains/%s/dns-records/%d", fqdn, row.ID), e.Token, nil, nil, 404)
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
