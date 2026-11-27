package native

import (
	"context"

	agentprovisioning "laz/internal/server/agent/provisioning"
)

type Client struct{ options Options }

func New(options Options) *Client { return &Client{options: options} }

// NetworkInventory only accepts the fixed shared address-inspection command.
func (c *Client) NetworkInventory(ctx context.Context, script string) (string, error) {
	return c.runSSH(ctx, script)
}

func (c *Client) runSSH(ctx context.Context, script string) (string, error) {
	if c.options.Execute != nil {
		return c.options.Execute(ctx, script)
	}
	conn, err := agentprovisioning.DialSSH(ctx, c.options.SSH)
	if err != nil {
		return "", &ConnectionError{err}
	}
	defer conn.Close()
	return agentprovisioning.RunSSH(ctx, conn, script)
}
