package ddns

import (
	"context"
	"errors"
	"net/http"
)

type DesecClient struct {
	client *http.Client
	base   string
}

func NewDesec() *DesecClient {
	return &DesecClient{client: NewDynv6().client, base: "https://desec.io/api/v1"}
}
func (c *DesecClient) Connect(ctx context.Context, e Entry, create bool) (ZoneRef, error) {
	var found struct {
		Name string `json:"name"`
	}
	path := "/domains/" + e.Zone() + "/"
	request := func(method, path string, body any) (int, error) {
		return requestJSON(ctx, c.client, c.base, "Token", method, path, e.Token, body, &found)
	}
	status, err := request("GET", path, nil)
	if err != nil {
		return "", err
	}
	if status == 404 && create {
		status, err = request("POST", "/domains/", map[string]string{"name": e.Zone()})
		if err != nil {
			return "", err
		}
		if status == 400 || status == 409 {
			status, err = request("GET", path, nil)
			if err != nil {
				return "", err
			}
			if status == 404 {
				return "", errors.New("DDNS: поддомен занят или достигнут лимит зон аккаунта")
			}
		}
	}
	if err = providerStatus(status); err != nil {
		return "", err
	}
	if found.Name != e.Zone() {
		return "", errors.New("DDNS: провайдер вернул некорректный ответ")
	}
	return ZoneRef(found.Name), nil
}
