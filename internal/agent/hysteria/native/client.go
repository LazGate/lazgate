package native

import (
	"context"
	"encoding/json"
	"fmt"
	hy2masquerade "laz/internal/common/protocol/hysteria/masquerade"
	"net/http"
	"time"
)

type Client struct {
	masqueradeRoot string
	options        Options
	run            func(context.Context, string, ...string) ([]byte, error)
	webPresent     func() (bool, error)
	baseURL        string
	secret         string
	http           *http.Client
}

func New(options Options) *Client {
	o := options.normalized()
	return &Client{
		masqueradeRoot: hy2masquerade.ManagedDirectory,
		options:        o, webPresent: o.WebPresent, run: o.Run,
		baseURL: o.BaseURL, secret: o.Secret,
		http: &http.Client{Timeout: 10 * time.Second},
	}
}

func (c *Client) get(ctx context.Context, target string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	c.auth(req)
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("hysteria stats api returned %s", res.Status)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func (c *Client) auth(req *http.Request) {
	if c.secret != "" {
		req.Header.Set("Authorization", c.secret)
	}
}
