package native

import (
	"context"
	"golang.org/x/crypto/ssh"

	agentprovisioning "laz/internal/server/agent/provisioning"
)

// Client belongs to one installation step and reuses its working SSH connection.
type Client struct {
	options Options
	conn    *ssh.Client
}

func (c *Client) Close() {
	if c.conn != nil {
		c.conn.Close()
		c.conn = nil
	}
}

func New(options Options) *Client { return &Client{options: options} }

// NetworkInventory only accepts the fixed shared address-inspection command.
func (c *Client) NetworkInventory(ctx context.Context, script string) (string, error) {
	return c.runSSH(ctx, script)
}

func (c *Client) FirewallCommand(ctx context.Context, script string) (string, error) {
	if c.options.Execute != nil {
		return c.options.Execute(ctx, script)
	}
	conn, err := agentprovisioning.DialSSH(ctx, c.options.SSH)
	if err != nil {
		return "", &ConnectionError{err}
	}
	defer conn.Close()
	return agentprovisioning.RunPrivilegedSSH(ctx, conn, script)
}

func (c *Client) runSSH(ctx context.Context, script string) (string, error) {
	if c.options.Execute != nil {
		return c.options.Execute(ctx, script)
	}
	if c.conn == nil {
		var err error
		c.conn, err = agentprovisioning.DialSSH(ctx, c.options.SSH)
		if err != nil {
			return "", &ConnectionError{err}
		}
	}
	return agentprovisioning.RunPrivilegedSSH(ctx, c.conn, script)
}
