package native

import (
	"context"
	"laz/internal/common/util"

	"golang.org/x/crypto/ssh"

	hy2config "laz/internal/common/protocol/hysteria/config"
	agentprovisioning "laz/internal/server/agent/provisioning"
)

const ConfigPath = "/etc/hysteria/config.yaml"

func (c *Client) ReadSettings(ctx context.Context, conn *ssh.Client) (hy2config.Config, error) {
	raw, err := c.runSSH(ctx, conn, "sudo cat "+util.ShellQuote(ConfigPath))
	if err != nil {
		return hy2config.Config{}, err
	}
	return decodeSettings(raw)
}

func (c *Client) WriteConfig(ctx context.Context, conn *ssh.Client, config string) error {
	script := "set -eu\nsudo id hysteria >/dev/null\nsudo install -d -m 750 -o hysteria -g hysteria /etc/hysteria\nsudo -n sh -c " + util.ShellQuote(agentprovisioning.InitialFile(ConfigPath, config+"\n", "600", "hysteria", "hysteria"))

	if _, err := c.runSSH(ctx, conn, script); err != nil {

		return c.SafeError(err)
	}
	return nil
}
