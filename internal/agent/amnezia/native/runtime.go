package native

import (
	"context"
	"fmt"
	"laz/internal/agent/common/command"
	"strings"
)

func (c *Client) Restart(ctx context.Context) error {
	_, err := c.runtime.Run(ctx, c.execArgv("systemctl", "restart", c.serviceUnit()), nil)
	return err
}

func (c *Client) SetRunning(ctx context.Context, running bool) error {
	action := "stop"
	if running {
		action = "start"
	}
	_, err := c.runtime.Run(ctx, c.execArgv("systemctl", action, c.serviceUnit()), nil)
	return err
}

func (c *Client) Status(ctx context.Context) (string, error) {
	res, err := c.runtime.Run(ctx, c.execArgv("systemctl", "show", "--property=ActiveState", "--value", c.serviceUnit()), nil)
	if err != nil {
		return "", err
	}
	status := strings.ToLower(strings.TrimSpace(res.Stdout))
	if status == "" {
		status = "unknown"
	}
	return status, nil
}

func (c *Client) Logs(ctx context.Context) (string, error) {
	res, err := c.runtime.Run(ctx, c.execArgv("journalctl", "--unit", c.serviceUnit(), "--lines", fmt.Sprintf("%d", c.logLines), "--no-pager"), nil)
	if err != nil {
		return "", err
	}
	return res.Stdout + res.Stderr, nil
}

func (c *Client) serviceUnit() string {
	name := c.service
	if name == "" {
		name = "awg-quick@" + c.iface
	}
	return strings.TrimSuffix(name, ".service") + ".service"
}

func (c *Client) InvocationID(ctx context.Context, _ string) (string, error) {
	return command.InvocationID(ctx, c.serviceUnit())
}
