package native

import (
	"context"
	"net/netip"

	"golang.org/x/crypto/ssh"

	agentprovisioning "laz/internal/server/agent/provisioning"
)

func (c *Client) CheckRoutes(ctx context.Context, conn *ssh.Client, subnet string) error {
	routes, err := agentprovisioning.RunSSH(ctx, conn, "ip -j -4 route show")
	if err != nil {
		return err
	}
	network, err := netip.ParsePrefix(subnet)
	if err != nil {
		return err
	}
	return checkAWGRoutes(routes, network)
}
