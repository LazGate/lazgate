package native

import (
	"context"
	"laz/internal/server/agent/provisioning"

	"golang.org/x/crypto/ssh"
)

func (c *Client) CreateUser(ctx context.Context, conn *ssh.Client, publicKey string) error {

	script, err := provisioning.SSHUserScript(AgentUser, publicKey)
	if err != nil {
		return err
	}
	if _, err := c.runSSH(ctx, conn, script); err != nil {

		return c.SafeError(err)
	}
	return nil
}
