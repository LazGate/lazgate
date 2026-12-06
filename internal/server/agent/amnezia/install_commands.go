package amnezia

import (
	"context"
	"errors"
	"net"

	"golang.org/x/crypto/ssh"

	"laz/internal/server/agent/amnezia/native"
	agentprovisioning "laz/internal/server/agent/provisioning"
)

func retryableSSH(err error) bool {
	if errors.Is(err, agentprovisioning.ErrSSHTrust) {
		return false
	}
	var connection *native.ConnectionError
	var missing *ssh.ExitMissingError
	var network net.Error
	return errors.As(err, &connection) || errors.As(err, &missing) || errors.As(err, &network)
}

func (i *Installer) bootstrapAccess(ctx context.Context, state AWGState, bootstrap agentprovisioning.SSHConfig) error {
	bootstrap.Trust = i.store
	conn, err := agentprovisioning.DialSSH(ctx, bootstrap)
	if err != nil {
		return &native.ConnectionError{Err: err}
	}
	defer conn.Close()
	run := func(ctx context.Context, script string) (string, error) {
		return agentprovisioning.RunPrivilegedSSH(ctx, conn, script)
	}
	if err := agentprovisioning.PrepareBootstrapAccess(ctx, run); err != nil {
		return err
	}
	client := i.nativeClient(state)
	defer client.Close()
	if err := client.CheckRoutes(ctx, conn, state.Input.Subnet); err != nil {
		return err
	}
	if err := client.ProvisionAccess(ctx, conn, accessSetup(state)); err != nil {
		return err
	}
	return client.VerifyAccess(ctx)
}
func handoff(ctx context.Context, client *native.Client, input native.InterfaceOptions) (native.ConfigurationDocument, error) {
	if err := client.VerifyInstaller(ctx); err != nil {
		return native.ConfigurationDocument{}, err
	}
	if err := client.PrepareManagedInterface(ctx, input); err != nil {
		return native.ConfigurationDocument{}, err
	}
	if err := client.StartInterface(ctx); err != nil {
		return native.ConfigurationDocument{}, err
	}
	if err := client.SeedSnapshot(ctx); err != nil {
		return native.ConfigurationDocument{}, err
	}
	if err := client.InstallRestoreHook(ctx); err != nil {
		return native.ConfigurationDocument{}, err
	}
	return client.ReadConfiguration(ctx)
}
