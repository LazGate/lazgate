package ddns

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
)

type CloudflareClient struct {
	client *http.Client
	base   string
}

func NewCloudflare() *CloudflareClient {
	return &CloudflareClient{client: newProviderHTTPClient(), base: "https://api.cloudflare.com/client/v4"}
}

type cfZone struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}
type cfResult[T any] struct {
	Success bool `json:"success"`
	Result  T    `json:"result"`
	Info    struct {
		TotalPages int `json:"total_pages"`
	} `json:"result_info"`
}

func cfRequest[T any](ctx context.Context, c *CloudflareClient, token Token, method, path string, body any) (cfResult[T], error) {
	var result cfResult[T]
	status, err := requestJSON(ctx, c.client, c.base, "Bearer", method, path, token, body, &result)
	if err == nil {
		err = providerStatus(status)
	}
	if err == nil && !result.Success {
		err = errors.New("DDNS: провайдер отклонил запрос. Проверьте права токена")
	}
	return result, err
}
func (c *CloudflareClient) Domains(ctx context.Context, token Token) ([]string, error) {
	names := []string{}
	for page := 1; page <= 100; page++ {
		r, err := cfRequest[[]cfZone](ctx, c, token, "GET", fmt.Sprintf("/zones?status=active&per_page=50&page=%d", page), nil)
		if err != nil {
			return nil, err
		}
		for _, z := range r.Result {
			if z.Status == "active" && validDomain(z.Name) {
				names = append(names, z.Name)
			}
		}
		if page >= r.Info.TotalPages {
			sort.Strings(names)
			return names, nil
		}
	}
	return nil, errors.New("DDNS: слишком много доменов. Ограничьте область доступа токена")
}

var cfID = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)

type cfRecord struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Content string `json:"content"`
}

const namespaceMarker = "lazgate-ddns-v1"

func (c *CloudflareClient) Connect(ctx context.Context, e Entry, create bool) (ZoneRef, error) {
	zones, err := cfRequest[[]cfZone](ctx, c, e.Token, "GET", "/zones?name="+url.QueryEscape(e.Domain)+"&status=active", nil)
	if err != nil {
		return "", err
	}
	var id string
	for _, z := range zones.Result {
		if z.Name == e.Domain && z.Status == "active" && cfID.MatchString(z.ID) {
			id = z.ID
			break
		}
	}
	if id == "" {
		return "", errors.New("DDNS: домен не найден или DNS ещё не подключён к провайдеру")
	}
	root := "/zones/" + id + "/dns_records"
	for _, kind := range []string{"NS", "CNAME"} {
		records, err := cfRequest[[]cfRecord](ctx, c, e.Token, "GET", root+"?name="+url.QueryEscape(e.Zone())+"&type="+kind, nil)
		if err != nil {
			return "", err
		}
		for _, r := range records.Result {
			if r.Type == "NS" || r.Type == "CNAME" {
				return "", errors.New("DDNS: поддомен уже используется для CNAME или делегирован другой DNS-службе")
			}
		}
	}
	marker := "_lazgate." + e.Zone()
	lookup := func() (bool, error) {
		r, err := cfRequest[[]cfRecord](ctx, c, e.Token, "GET", root+"?name="+url.QueryEscape(marker), nil)
		if err != nil {
			return false, err
		}
		for _, item := range r.Result {
			if item.Type == "TXT" && item.Name == marker && (item.Content == namespaceMarker || item.Content == `"`+namespaceMarker+`"`) {
				return true, nil
			}
		}
		if len(r.Result) > 0 {
			return false, errors.New("DDNS: служебное имя поддомена уже занято")
		}
		return false, nil
	}
	found, err := lookup()
	if err != nil {
		return "", err
	}
	if !found {
		if !create {
			return "", errors.New("DDNS: служебная запись поддомена не найдена")
		}
		_, createErr := cfRequest[cfRecord](ctx, c, e.Token, "POST", root, map[string]any{"type": "TXT", "name": marker, "content": namespaceMarker, "ttl": 300})
		// Re-read after a timeout/conflict as well: the write may have reached the provider.
		found, err = lookup()
		if err != nil {
			if createErr != nil {
				return "", createErr
			}
			return "", err
		}
		if !found {
			if createErr != nil {
				return "", createErr
			}
			return "", errors.New("DDNS: служебная запись поддомена не найдена")
		}
	}
	return ZoneRef(id), nil
}
