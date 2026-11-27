package native

import (
	"context"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"

	hy2masquerade "laz/internal/common/protocol/hysteria/masquerade"
	agentprovisioning "laz/internal/server/agent/provisioning"
)

func (c *Client) RemoveInstallation(ctx context.Context, conn *ssh.Client, serviceName string) error {
	serviceName = strings.TrimSpace(serviceName)
	if serviceName == "" {
		serviceName = "hysteria-server"
	}
	script := fmt.Sprintf(`set +e
HYSTERIA_SERVICE=%[1]s
AGENT_SERVICE=lazgate-hysteria-agent
AGENT_USER=%[2]s

sudo systemctl stop "$HYSTERIA_SERVICE" || true
sudo systemctl stop hysteria-server || true
sudo systemctl stop hysteria || true
sudo systemctl stop "$AGENT_SERVICE" || true

sudo systemctl disable "$HYSTERIA_SERVICE" || true
sudo systemctl disable hysteria-server || true
sudo systemctl disable hysteria || true
sudo systemctl disable "$AGENT_SERVICE" || true

sudo rm -f "/etc/systemd/system/${HYSTERIA_SERVICE}.service" || true
sudo rm -f "/lib/systemd/system/${HYSTERIA_SERVICE}.service" || true
sudo rm -f "/usr/lib/systemd/system/${HYSTERIA_SERVICE}.service" || true
sudo rm -f /etc/systemd/system/hysteria-server.service || true
sudo rm -f /etc/systemd/system/hysteria.service || true
sudo rm -f /etc/systemd/system/lazgate-hysteria-agent.service || true
sudo rm -f /lib/systemd/system/hysteria-server.service || true
sudo rm -f /lib/systemd/system/hysteria.service || true
sudo rm -f /usr/lib/systemd/system/hysteria-server.service || true
sudo rm -f /usr/lib/systemd/system/hysteria.service || true

sudo rm -f /usr/local/bin/hysteria /usr/bin/hysteria || true
sudo rm -rf /etc/hysteria /var/lib/hysteria /var/cache/hysteria /var/log/hysteria %[3]s || true
sudo rm -f /etc/logrotate.d/hysteria || true

sudo rm -f /usr/local/bin/lazgate-hysteria-agent /usr/bin/lazgate-hysteria-agent || true
sudo rm -rf /etc/lazgate-hysteria-agent /var/lib/lazgate-hysteria-agent /var/cache/lazgate-hysteria-agent /var/log/lazgate-hysteria-agent || true

cleanup_script=$(mktemp /tmp/lazgate-hysteria-agent-uninstall.XXXXXX.sh) || exit 0
cat > "$cleanup_script" <<'CLEANUP'
#!/bin/sh
set +e
sleep 2
AGENT_USER=lazgate-hysteria-agent
rm -f /etc/sudoers.d/lazgate-hysteria-agent || true
pkill -u "$AGENT_USER" || true
userdel -r "$AGENT_USER" || userdel "$AGENT_USER" || true
rm -rf /home/${AGENT_USER} || true
groupdel "$AGENT_USER" || true
systemctl daemon-reload || true
systemctl reset-failed || true
rm -f "$0" || true
CLEANUP
sudo chown root:root "$cleanup_script" || true
sudo chmod 700 "$cleanup_script" || true
sudo sh -c "nohup sh '$cleanup_script' >/dev/null 2>&1 &" || true

exit 0`, agentprovisioning.ShellQuote(serviceName), AgentUser, agentprovisioning.ShellQuote(hy2masquerade.ManagedDirectory))
	_, err := c.runSSH(ctx, conn, script)
	return err
}
