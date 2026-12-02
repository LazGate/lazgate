package native

import (
	"context"
	"errors"
	"golang.org/x/crypto/ssh"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
)

// RemoveInstallation only cleans the selected host installation. The durable
// procedure owns the agent, integrations and last-consumer dependency cleanup.
func (c *Client) RemoveInstallation(ctx context.Context, conn *ssh.Client, service string, installation ...util.UUID) error {
	if service != "" && service != "hysteria-server" {
		return errors.New("unsupported Hysteria service")
	}
	if len(installation) != 1 || installation[0].IsZero() {
		return errors.New("installation identity is required for cleanup")
	}
	return provisioning.RunUninstall(ctx, conn, uninstall.Hysteria, installation[0])
}
