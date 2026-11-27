package native

import (
	"context"

	"golang.org/x/crypto/ssh"

	agentprovisioning "laz/internal/server/agent/provisioning"
)

func (c *Client) StartService(ctx context.Context, conn *ssh.Client, serviceName string) error {

	if _, err := c.runSSH(ctx, conn, "sudo systemctl daemon-reload && sudo systemctl enable "+agentprovisioning.ShellQuote(serviceName)+" && sudo systemctl restart "+agentprovisioning.ShellQuote(serviceName)); err != nil {

		return c.SafeError(err)
	}

	return nil
}

func (c *Client) CheckService(ctx context.Context, conn *ssh.Client, serviceName string, statsEnabled bool, statsListen string) error {

	script := "sudo systemctl is-active --quiet " + agentprovisioning.ShellQuote(serviceName) + " && test -s /etc/hysteria/config.yaml && hysteria version >/dev/null 2>&1"
	if statsEnabled {
		script += " && sudo grep -q " + agentprovisioning.ShellQuote("listen: "+statsListen) + " /etc/hysteria/config.yaml"
	}
	_, err := c.runSSH(ctx, conn, script)
	return err
}

func (c *Client) Logs(ctx context.Context, conn *ssh.Client, serviceName string) (string, error) {
	return c.runSSH(ctx, conn, "sudo journalctl -u "+agentprovisioning.ShellQuote(serviceName)+" -n 40 --no-pager")
}

func (c *Client) DetectService(ctx context.Context, conn *ssh.Client) (string, error) {
	for _, name := range []string{"hysteria-server", "hysteria"} {
		if _, err := c.runSSH(ctx, conn, "systemctl cat "+agentprovisioning.ShellQuote(name)+" >/dev/null 2>&1"); err == nil {
			return name, nil
		}
	}
	return "hysteria-server", nil
}
