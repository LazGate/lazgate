package ddns

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"
)

type Dynv6Client struct {
	client *http.Client
	base   string
}

func NewDynv6() *Dynv6Client {
	return &Dynv6Client{base: "https://dynv6.com/api/v2", client: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

type zone struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Connect only registers a namespace. It never sets the service host's IP as a VPN address.
func (c *Dynv6Client) Connect(ctx context.Context, e Entry, create bool) (ZoneRef, error) {
	var found zone
	status, err := c.request(ctx, http.MethodGet, "/zones/by-name/"+e.Zone(), e.Token, nil, &found)
	if err != nil {
		return "", err
	}
	if status == http.StatusNotFound && create {
		status, err = c.request(ctx, http.MethodPost, "/zones", e.Token, map[string]string{"name": e.Zone()}, &found)
		if err != nil {
			return "", err
		}
		// Another request, or an interrupted attempt, may already have registered the zone.
		if status == 409 || status == 422 {
			status, err = c.request(ctx, http.MethodGet, "/zones/by-name/"+e.Zone(), e.Token, nil, &found)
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
	if found.ID <= 0 || found.Name != e.Zone() {
		return "", errors.New("DDNS: провайдер вернул некорректный ответ")
	}
	return ZoneRef(strconv.FormatInt(found.ID, 10)), nil
}
func providerStatus(status int) error {
	switch status {
	case 200, 201:
		return nil
	case 401, 403:
		return errors.New("DDNS: токен недействителен или не даёт доступа к зоне")
	case 400:
		return errors.New("DDNS: провайдер отклонил запрос. Проверьте права токена")
	case 404:
		return errors.New("DDNS: зона не найдена у провайдера")
	case 409, 422:
		return errors.New("DDNS: поддомен занят или недоступен для регистрации")
	case 429:
		return errors.New("DDNS: превышен лимит запросов провайдера. Повторите позже")
	default:
		return errors.New("DDNS: провайдер временно недоступен. Повторите позже")
	}
}
func (c *Dynv6Client) request(ctx context.Context, method, path string, token Token, body any, result any) (int, error) {
	return requestJSON(ctx, c.client, c.base, "Bearer", method, path, token, body, result)
}
func requestJSON(ctx context.Context, client *http.Client, base, scheme, method, path string, token Token, body, result any) (status int, requestErr error) {
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			return 0, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(raw))
	if err != nil {
		return 0, err
	}
	if observer, ok := ctx.Value(observerKey{}).(Observer); ok {
		finish, err := observer(ctx, method, req.URL.Host, req.URL.EscapedPath())
		if err != nil {
			return 0, err
		}
		defer func() {
			if e := finish(status, requestErr); e != nil && requestErr == nil {
				requestErr = e
			}
		}()
	}
	req.Header.Set("Authorization", scheme+" "+string(token))
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, errors.New("DDNS: не удалось связаться с провайдером")
	}
	defer res.Body.Close()
	if (res.StatusCode == 200 || res.StatusCode == 201) && result != nil {
		if err = json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(result); err != nil {
			return 0, errors.New("DDNS: провайдер вернул некорректный ответ")
		}
	}
	// Never expose the provider's response body: it can contain credentials.
	return res.StatusCode, nil
}
