package ddns

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"laz/internal/common/domainname"
	"net"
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
func providerStatus(status int) error {
	if status >= 200 && status < 300 {
		return nil
	}
	reason := "провайдер временно недоступен; повторите чтение"
	switch status {
	case 401:
		reason = "токен недействителен; замените токен"
	case 403:
		reason = "токен не даёт доступа к выбранному ресурсу; проверьте права"
	case 404:
		reason = "ресурс не найден или недоступен токену; проверьте зону"
	case 400, 422:
		reason = "провайдер отклонил параметры запроса; проверьте параметры"
	case 409:
		reason = "конфликт состояния ресурса; обновите план"
	case 429:
		reason = "превышен лимит запросов; повторите позже"
	}
	return &ProviderError{Status: status, Reason: reason}
}
func (c *Dynv6Client) request(ctx context.Context, method, path string, token Token, body any, result any, allowed ...int) (int, error) {
	return requestJSON(ctx, c.client, c.base, "Bearer", method, path, token, body, result, allowed...)
}
func requestJSONPage(ctx context.Context, client *http.Client, base, scheme, method, path string, token Token, body, result any, headers *http.Header) (status int, requestErr error) {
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
			observedErr := requestErr
			if observedErr == nil && status >= 400 {
				observedErr = providerStatus(status)
			}
			if e := finish(status, observedErr); e != nil && requestErr == nil {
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
		var timeout net.Error
		if errors.As(err, &timeout) && timeout.Timeout() {
			return 0, errors.New("DDNS: таймаут ответа провайдера; повторите чтение состояния")
		}
		return 0, errors.New("DDNS: не удалось связаться с провайдером")
	}
	defer res.Body.Close()
	if headers != nil {
		*headers = res.Header.Clone()
	}
	if res.StatusCode >= 400 {
		e := providerStatus(res.StatusCode).(*ProviderError)
		if detail := providerDiagnostic(res.Body, token, body); detail != "" {
			e.Reason += ": " + detail
		}
		e.RetryAt = retryAfter(res.Header.Get("Retry-After"), time.Now())
		e.Method = method
		e.Resource = req.URL.Host + req.URL.EscapedPath()
		return res.StatusCode, e
	}
	if (res.StatusCode == 200 || res.StatusCode == 201) && result != nil {
		if err = json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(result); err != nil {
			return res.StatusCode, errors.New("DDNS: провайдер вернул некорректный ответ")
		}
	}
	// Successful response bodies are decoded only into the requested schema.
	return res.StatusCode, nil
}
