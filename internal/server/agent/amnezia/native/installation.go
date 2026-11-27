package native

import (
	"context"
	"fmt"
)

const AWGInstallerVersion = "v6.1.1"

type InstallerState uint8

const (
	InstallerStopped InstallerState = iota
	InstallerPending
	InstallerComplete
)

// InstallerStatus decodes the installer's vocabulary without deciding whether to
// wait, resume, or hand off. Those decisions also depend on persisted state.
type InstallerStatus struct {
	BootID         string
	RebootStage    bool
	State          InstallerState
	step, exitCode string
}

func (s InstallerStatus) Failure() error {
	return fmt.Errorf("INSTALLER_FAILED: step %s exited %s; inspect root-only installer journal", s.step, s.exitCode)
}

// InterfaceOptions contains only the parameters understood by the native installer.
type InterfaceOptions struct {
	NodeName   string
	ListenPort int
	Subnet     string
}

func (c *Client) Prepare(ctx context.Context) (string, error) {
	out, err := c.runSSH(ctx, awgPrepareScript())
	if err != nil {
		return "", err
	}
	return decodePrepareBootID(out)
}

func (c *Client) Launch(ctx context.Context, input InterfaceOptions) error {
	_, err := c.runSSH(ctx, awgLaunchScript(input))
	return err
}

func (c *Client) Poll(ctx context.Context) (InstallerStatus, error) {
	out, err := c.runSSH(ctx, `sudo -n sh -c 'cat /proc/sys/kernel/random/boot_id; if test -f /root/awg/setup_state; then cat /root/awg/setup_state; else echo absent; fi; cat /var/lib/lazgate-amnezia-agent/provision/exit-code 2>/dev/null || echo running'`)
	if err != nil {
		return InstallerStatus{}, err
	}
	return decodeInstallerStatus(out)
}

func (c *Client) VerifyInstaller(ctx context.Context) error {
	_, err := c.runSSH(ctx, verifyInstallerScript)
	return err
}
