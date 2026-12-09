package native

import (
	"context"

	"golang.org/x/crypto/ssh"

	agentprovisioning "laz/internal/server/agent/provisioning"
)

type Client struct{ options Options }

func New(options Options) *Client { return &Client{options: options} }

func (c *Client) runSSH(ctx context.Context, conn *ssh.Client, script string) (string, error) {
	if c.options.Execute != nil {
		return c.options.Execute(ctx, conn, script)
	}
	return agentprovisioning.RunPrivilegedSSH(ctx, conn, script)
}
