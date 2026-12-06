package hysteria

import (
	"context"

	"golang.org/x/crypto/ssh"

	"laz/internal/common/firewall"
	"laz/internal/common/managedweb"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
)

// The QUIC listener remains independent of HTTP-01 and masquerade ports.
func (i *Installer) ensureUFWListener(ctx context.Context, conn *ssh.Client, state InstallState, port int) error {
	return i.ensureUFWPort(ctx, conn, state, firewall.UDP, port)
}

func (i *Installer) ensureUFWPort(ctx context.Context, conn *ssh.Client, state InstallState, transport firewall.Transport, port int) error {
	run, fresh := i.firewallRunners(conn, state)
	return provisioning.EnsureUFWListener(ctx, run, fresh, uninstall.Hysteria, state.Input.SSHHost, state.InstallationID, transport, port)
}

func (i *Installer) ensureBoundUFWPort(ctx context.Context, conn *ssh.Client, state InstallState, bind string, transport firewall.Transport, port int) error {
	run, fresh := i.firewallRunners(conn, state)
	return provisioning.EnsureBoundUFWListener(ctx, run, fresh, uninstall.Hysteria, state.InstallationID, bind, transport, port)
}

func (i *Installer) ensureSharedHTTPS(ctx context.Context, conn *ssh.Client, state InstallState) error {
	run, fresh := i.firewallRunners(conn, state)
	return provisioning.EnsureHysteriaWildcardWebUFW(ctx, run, fresh, state.Input.SSHHost, state.InstallationID, managedweb.HTTPSPort, true)
}

func (i *Installer) firewallRunners(conn *ssh.Client, state InstallState) (provisioning.RunCommand, provisioning.RunCommand) {
	run := func(ctx context.Context, script string) (string, error) {
		return provisioning.RunPrivilegedSSH(ctx, conn, script)
	}
	fresh := func(ctx context.Context, script string) (string, error) {
		var output string
		err := i.withLazgate(ctx, state, func(conn *ssh.Client) error {
			var err error
			output, err = provisioning.RunPrivilegedSSH(ctx, conn, script)
			return err
		})
		return output, err
	}
	return run, fresh
}
