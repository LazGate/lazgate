package native

import (
	"context"
	"fmt"

	"golang.org/x/crypto/ssh"

	hy2config "laz/internal/common/protocol/hysteria/config"
	agentprovisioning "laz/internal/server/agent/provisioning"
)

const ConfigPath = "/etc/hysteria/config.yaml"

func (c *Client) ReadSettings(ctx context.Context, conn *ssh.Client) (hy2config.Config, error) {
	raw, err := c.runSSH(ctx, conn, "sudo cat "+agentprovisioning.ShellQuote(ConfigPath))
	if err != nil {
		return hy2config.Config{}, err
	}
	return decodeSettings(raw)
}

func (c *Client) WriteConfig(ctx context.Context, conn *ssh.Client, config string) error {
	script := fmt.Sprintf(`sudo install -d -m 755 /etc/hysteria
sudo tee %[1]s >/dev/null <<'EOF_CONFIG'
%[2]s
EOF_CONFIG
if id hysteria >/dev/null 2>&1; then
  sudo chown hysteria:hysteria %[1]s
  sudo chmod 600 %[1]s
else
  sudo chmod 644 %[1]s
fi`, agentprovisioning.ShellQuote(ConfigPath), config)
	if _, err := c.runSSH(ctx, conn, script); err != nil {

		return c.SafeError(err)
	}
	return nil
}
