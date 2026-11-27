package native

import (
	"context"
	"errors"
	"fmt"
	"io"
	"laz/internal/agent/common/command"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (c *Client) DumpStreams(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/dump/streams", nil)
	if err != nil {
		return "", err
	}
	c.auth(req)
	res, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", fmt.Errorf("hysteria stats api returned %s", res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 128*1024))
	if err != nil {
		return "", err
	}
	return string(body), nil
}

func (c *Client) Restart(ctx context.Context) (string, error) {
	out, err := c.run(ctx, "sudo", "systemctl", "restart", c.options.ServiceName)
	if err != nil && strings.Contains(strings.ToLower(string(out)), "address already in use") {
		err = &addressInUseError{err}
	}
	return string(out), err
}

func (c *Client) SetRunning(ctx context.Context, running bool) error {
	action := "stop"
	if running {
		action = "start"
	}
	_, err := c.run(ctx, "sudo", "systemctl", action, c.options.ServiceName)
	return err
}

func (c *Client) Logs(ctx context.Context) (string, error) {
	lines := DefaultLogLines
	if c.options.LogLines > 0 {
		lines = c.options.LogLines
	}
	out, err := c.run(ctx, "sudo", "journalctl", "-u", c.options.ServiceName, "-n", strconv.Itoa(lines), "--no-pager")
	return string(out), err
}

func (c *Client) Status(ctx context.Context) (string, error) {
	out, err := c.run(ctx, "systemctl", "show", c.options.ServiceName, "--property=ActiveState", "--value")
	status := strings.TrimSpace(string(out))
	if err == nil && status == "" {
		return "", ErrEmptyStatus
	}
	return status, err
}

func (c *Client) InvocationID(ctx context.Context, _ string) (string, error) {
	return command.InvocationID(ctx, c.options.ServiceName)
}

func (c *Client) CheckHealth(ctx context.Context) error {
	_, err := c.run(ctx, "sudo", "systemctl", "is-active", "--quiet", c.options.ServiceName)
	if err != nil || c.baseURL == "" {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", c.baseURL+"/online", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", c.secret)
	res, err := (&http.Client{Timeout: time.Second}).Do(req)
	if res != nil {
		defer res.Body.Close()
	}
	if err != nil {
		return err
	}
	if res.StatusCode != 200 {
		return errors.New("statistics API unavailable")
	}
	return nil
}
