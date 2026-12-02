package ddns

import (
	"context"
	"errors"
	"fmt"
)

type twDNSRecord struct {
	ID   int64
	Type string
	Data struct{ Value string }
}

// The v1 endpoint is paginated even for a single subdomain. Read all pages
// before returning any result; an empty intermediate page is not absence.
func (c *TimewebClient) listRecords(ctx context.Context, e Entry, name string) ([]twDNSRecord, error) {
	out := []twDNSRecord{}
	for offset := 0; offset < 10000; {
		var response struct {
			DNSRecords []twDNSRecord `json:"dns_records"`
			Meta       struct {
				Total *int `json:"total"`
			} `json:"meta"`
		}
		status, err := requestJSON(ctx, c.client, c.base, "Bearer", "GET", fmt.Sprintf("/domains/%s/dns-records?limit=100&offset=%d", name+"."+e.Zone(), offset), e.Token, nil, &response)
		if err != nil && !(offset == 0 && isProviderStatus(err, 404)) {
			return nil, err
		}
		if status == 404 && offset == 0 {
			return out, nil
		}
		if err = providerStatus(status); err != nil {
			return nil, err
		}
		out = append(out, response.DNSRecords...)
		offset += len(response.DNSRecords)
		if response.Meta.Total == nil {
			if len(response.DNSRecords) < 100 {
				return out, nil
			}
		} else if offset >= *response.Meta.Total {
			return out, nil
		}
		if len(response.DNSRecords) == 0 {
			return nil, errors.New("DDNS: неполная страница записей Timeweb")
		}
	}
	return nil, errors.New("DDNS: слишком много DNS-записей Timeweb")
}
