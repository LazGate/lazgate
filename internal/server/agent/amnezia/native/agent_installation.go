package native

import (
	"context"

	agentprovisioning "laz/internal/server/agent/provisioning"
)

func (c *Client) InstallAgent(ctx context.Context, input agentprovisioning.AgentInstallScriptInput) error {
	if _, err := c.runSSH(agentprovisioning.WithActionName(ctx, "Install agent files and service"), RenderAgentInstallScript(input)); err != nil {
		return err
	}
	_, err := c.runSSH(agentprovisioning.WithActionName(ctx, "Activate the agent service"), agentprovisioning.AgentActivationScript("lazgate-amnezia-agent"))
	return err
}

func RenderAgentInstallScript(input agentprovisioning.AgentInstallScriptInput) string {
	return "set -eu\nsudo chgrp lazgate-amnezia-agent /etc/amnezia\nsudo chmod g+x /etc/amnezia\nsudo chown -R lazgate-amnezia-agent:lazgate-amnezia-agent /etc/amnezia/amneziawg\n" + agentprovisioning.RenderAgentInstallScript(input, "lazgate-amnezia-agent", "lazgate-amnezia-agent", awgAgentUnit())
}

func awgAgentUnit() string {
	return `[Unit]
Description=LazGate native AmneziaWG Agent
After=network-online.target awg-quick@awg0.service
Wants=network-online.target awg-quick@awg0.service

[Service]
UMask=0077
ExecStart=/usr/local/bin/lazgate-amnezia-agent --config /etc/lazgate-amnezia-agent/config.yaml
Restart=always
RestartSec=5
User=lazgate-amnezia-agent
Group=lazgate-amnezia-agent
RuntimeDirectory=lazgate-amnezia-agent
RuntimeDirectoryMode=0700
NoNewPrivileges=false
CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW CAP_SETUID CAP_SETGID CAP_DAC_OVERRIDE CAP_CHOWN CAP_FOWNER CAP_AUDIT_WRITE
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=/var/lib/lazgate-amnezia-agent /dev/shm /etc/amnezia/amneziawg
LockPersonality=true

[Install]
WantedBy=multi-user.target
`
}
