package native

import (
	"context"
	"fmt"
	"laz/internal/common/diagnostics"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	"strings"
)

const AWGInstallerVersion = "lazgate-native-2"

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
	failureLog     string
}

func (s InstallerStatus) Failure() error {
	return fmt.Errorf("INSTALLER_FAILED: step %s exited %s: %s", s.step, s.exitCode, s.failureLog)
}

// InterfaceOptions contains only the parameters understood by the native installer.
type InterfaceOptions struct {
	Configuration *model.AmneziaWGNodeConfig
	NodeName      string
	ListenPort    int
	Subnet        string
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
	out, err := c.runSSH(ctx, `sudo -n sh -c 'cat /proc/sys/kernel/random/boot_id; if test -f /root/awg/setup_state && ! test -f /var/lib/lazgate-amnezia-agent/provision/native-installer; then cat /root/awg/setup_state; else echo absent; fi; cat /var/lib/lazgate-amnezia-agent/provision/exit-code 2>/dev/null || { `+legacyProcessProbe+`; }'`)
	if err != nil {
		return InstallerStatus{}, err
	}
	status, err := decodeInstallerStatus(out)
	if err == nil && status.State == InstallerStopped {
		log, readErr := c.runSSH(ctx, "sudo -n tail -c 8000 /var/lib/lazgate-amnezia-agent/provision/installer.log")
		if readErr == nil {
			status.failureLog = diagnostics.Text(log)
		}
	}
	return status, err
}

func (c *Client) VerifyInstaller(ctx context.Context) error {
	_, err := c.runSSH(ctx, verifyInstallerScript)
	return err
}

func (c *Client) InstallerRunning(ctx context.Context) (bool, error) {
	out, err := c.runSSH(ctx, `sudo -n sh -c 'if systemctl is-active --quiet lazgate-amnezia-agent-install.service || test "$(systemctl show -p ActiveState --value lazgate-amnezia-agent-install.service)" = activating; then echo RUNNING; else echo STOPPED; fi'`)
	return strings.TrimSpace(out) != "STOPPED", err
}

func (c *Client) CancelStages(ctx context.Context) (bool, error) {
	return provisioning.CancelStages(ctx, func(ctx context.Context, script string) (string, error) {
		return c.runSSH(ctx, "sudo -n sh -c "+util.ShellQuote(script))
	})
}
