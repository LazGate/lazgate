package ddns

import (
	"context"
	"fmt"
	"net/url"
)

func (c *Dynv6Client) UpdateRecord(ctx context.Context, e Entry, name string, before, after Record) error {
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
		if recordNameMatches(r.Name, name, e.Zone()) && r.Type == before.Type && equalIP(r.Data, before.Value) {
			status, err = c.request(ctx, "PATCH", fmt.Sprintf("/zones/%s/records/%d", e.ZoneID, r.ID), e.Token, map[string]string{"data": after.Value}, nil)
			if err != nil {
				return err
			}
			return providerStatus(status)
		}
	}
	return ErrPlanChanged
}

// deSEC's mutation unit is an RRset. Preserve its TTL, and verify every old
// value before replacing the set; a single-value DELETE must not erase siblings.
func (c *DesecClient) ReplaceRRSet(ctx context.Context, e Entry, name string, before, after []Record) error {
	kind := ""
	if len(before) > 0 {
		kind = before[0].Type
	} else if len(after) > 0 {
		kind = after[0].Type
	} else {
		return nil
	}
	path := "/domains/" + e.Zone() + "/rrsets/" + url.PathEscape(name) + "/" + kind + "/"
	var row struct {
		Records []string
		TTL     int
	}
	status, err := requestJSON(ctx, c.client, c.base, "Token", "GET", path, e.Token, nil, &row, 404)
	if err != nil {
		return err
	}
	if status != 404 {
		if err = providerStatus(status); err != nil {
			return err
		}
	}
	actual := []Record{}
	for _, v := range row.Records {
		actual = append(actual, Record{kind, v})
	}
	if !sameRecords(actual, before) {
		return ErrPlanChanged
	}
	method := "PUT"
	var body any
	if len(after) == 0 {
		method = "DELETE"
	} else {
		values := []string{}
		for _, r := range after {
			values = append(values, r.Value)
		}
		if status == 404 {
			method = "POST"
			path = "/domains/" + e.Zone() + "/rrsets/"
			row.TTL = 3600
		}
		body = map[string]any{"subname": name, "type": kind, "records": values, "ttl": row.TTL}
	}
	status, err = requestJSON(ctx, c.client, c.base, "Token", method, path, e.Token, body, nil)
	if err != nil {
		return err
	}
	return providerStatus(status)
}
func (c *CloudflareClient) UpdateRecord(ctx context.Context, e Entry, name string, before, after Record) error {
	fqdn := name + "." + e.Zone()
	for page := 1; page <= 100; page++ {
		rows, err := cfRequest[[]struct {
			ID, Name, Type, Content string
			Proxied                 bool
		}](ctx, c, e.Token, "GET", fmt.Sprintf("/zones/%s/dns_records?name=%s&per_page=100&page=%d", e.ZoneID, url.QueryEscape(fqdn), page), nil)
		if err != nil {
			return err
		}
		for _, r := range rows.Result {
			if recordNameMatches(r.Name, name, e.Zone()) && r.Type == before.Type && equalIP(r.Content, before.Value) {
				if r.Proxied || !cfID.MatchString(r.ID) {
					return ErrPlanChanged
				}
				_, err = cfRequest[cfRecord](ctx, c, e.Token, "PATCH", "/zones/"+string(e.ZoneID)+"/dns_records/"+r.ID, map[string]string{"content": after.Value})
				return err
			}
		}
		if page >= rows.Info.TotalPages {
			break
		}
	}
	return ErrPlanChanged
}
func (c *TimewebClient) UpdateRecord(ctx context.Context, e Entry, name string, before, after Record) error {
	fqdn := name + "." + e.Zone()
	rows, err := c.listRecords(ctx, e, name)
	if err != nil {
		return err
	}
	var status int
	for _, r := range rows {
		if r.Type == before.Type && equalIP(r.Data.Value, before.Value) {
			status, err = requestJSON(ctx, c.client, c.base, "Bearer", "PATCH", fmt.Sprintf("/domains/%s/dns-records/%d", fqdn, r.ID), e.Token, map[string]string{"type": after.Type, "value": after.Value}, nil)
			if err != nil {
				return err
			}
			return providerStatus(status)
		}
	}
	return ErrPlanChanged
}
