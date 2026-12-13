package native

import (
	"context"
	"laz/internal/common/util"

	"golang.org/x/crypto/ssh"

	hy2masquerade "laz/internal/common/protocol/hysteria/masquerade"
	agentprovisioning "laz/internal/server/agent/provisioning"
)

const (
	AgentUser       = "lazgate-hysteria-agent"
	AgentBinaryName = "lazgate-hysteria-agent"
)

func RenderAgentInstallScript(input agentprovisioning.AgentInstallScriptInput) string {
	return "set -eu\nsudo usermod -a -G hysteria " + AgentUser + "\nsudo install -d -o root -g root -m 755 " + util.ShellQuote(hy2masquerade.ManagedDirectory) + "\n" + agentprovisioning.RenderAgentInstallScript(input, AgentUser, AgentBinaryName, AgentUnit())
}

func AgentUnit() string {
	return `[Unit]
Description=LazGate Agent
After=network-online.target
Wants=network-online.target

[Service]
UMask=0077
ExecStart=/usr/local/bin/` + AgentBinaryName + ` --config /etc/lazgate-hysteria-agent/config.yaml
Restart=always
RestartSec=5
User=` + AgentUser + `
Group=` + AgentUser + `
RuntimeDirectory=` + AgentUser + `
RuntimeDirectoryMode=0700
# The agent invokes the installation's sudo rules for runtime/configuration changes.
NoNewPrivileges=false
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/lazgate-hysteria-agent /etc/hysteria ` + hy2masquerade.ManagedDirectory + ` -/opt/lazgate/caddy-sites
LockPersonality=true

[Install]
WantedBy=multi-user.target
`
}

func (c *Client) InstallAgent(ctx context.Context, conn *ssh.Client, input agentprovisioning.AgentInstallScriptInput) error {
	if err := agentprovisioning.ValidateAgentServerTrustMaterial(input.ServerCAPEM); err != nil {
		return err
	}
	if _, err := c.runSSH(agentprovisioning.WithActionName(ctx, "Install agent files and service"), conn, RenderAgentInstallScript(input)); err != nil {
		return c.SafeError(err)
	}
	_, err := c.runSSH(agentprovisioning.WithActionName(ctx, "Activate the agent service"), conn, agentprovisioning.AgentActivationScript(AgentBinaryName))
	return c.SafeError(err)
}
