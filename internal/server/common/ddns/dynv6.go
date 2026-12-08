package ddns

import (
	"context"
	"errors"
	"laz/internal/common/domainname"
	"net/http"
	"strconv"
)

type Dynv6Client struct {
	client *http.Client
	base   string
}

func NewDynv6() *Dynv6Client {
	return &Dynv6Client{base: "https://dynv6.com/api/v2", client: newProviderHTTPClient()}
}

type zone struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Connect only registers a namespace. It never sets the service host's IP as a VPN address.
func (c *Dynv6Client) Connect(ctx context.Context, e Entry, create bool) (ZoneRef, error) {
	var found zone
	status, err := c.request(ctx, http.MethodGet, "/zones/by-name/"+e.Zone(), e.Token, nil, &found)
	if err != nil && !(create && isProviderStatus(err, 404)) {
		return "", err
	}
	if status == http.StatusNotFound && create {
		status, err = c.request(ctx, http.MethodPost, "/zones", e.Token, map[string]string{"name": e.Zone()}, &found)
		if err != nil && !isProviderStatus(err, 409, 422) {
			return "", err
		}
		// Another request, or an interrupted attempt, may already have registered the zone.
		if status == 409 || status == 422 {
			createErr := err
			status, err = c.request(ctx, http.MethodGet, "/zones/by-name/"+e.Zone(), e.Token, nil, &found)
			if isProviderStatus(err, 404) && createErr != nil {
				return "", createErr
			}
			if err != nil {
				return "", err
			}
			if status == 404 {
				return "", errors.New("DDNS: поддомен занят или недоступен для регистрации")
			}
		}
	}
	if err = providerStatus(status); err != nil {
		return "", err
	}
	normalized, _ := domainname.Domain(found.Name)
	if found.ID <= 0 || normalized != e.Zone() {
		return "", errors.New("DDNS: провайдер вернул некорректный ответ")
	}
	return ZoneRef(strconv.FormatInt(found.ID, 10)), nil
}
func (c *Dynv6Client) request(ctx context.Context, method, path string, token Token, body any, result any, allowed ...int) (int, error) {
	return requestJSON(ctx, c.client, c.base, "Bearer", method, path, token, body, result, allowed...)
}
