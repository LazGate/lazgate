package provisioning

import (
	"context"
	"golang.org/x/crypto/ssh"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"strings"
)

type NodeSSHStore interface {
	SSHTrustStore
	GetActiveNodeInstance(util.UUID) (model.NodeInstance, error)
}

// RunNodeScript uses the installation's stored, trusted SSH identity.
func RunNodeScript(ctx context.Context, st NodeSSHStore, id util.UUID, script string) (string, error) {
	i, err := st.GetActiveNodeInstance(id)
	if err != nil {
		return "", err
	}
	c, err := DialSSH(ctx, SSHConfig{Trust: st, Host: i.Host, Port: i.SSHPort, User: i.SSHUser, PrivateKey: i.SSHKey})
	if err != nil {
		return "", err
	}
	defer c.Close()
	return RunPrivilegedSSH(ctx, c, script)
}

// RunSSH transports this wrapper on stdin. Its nested privileged shell must
// also receive the payload on stdin, never through an exec argument.
func nodeScriptInput(script string) string {
	return ShellInput("sudo -n sh -s", script)
}

// ShellInput sends a nested shell body on stdin. command is a trusted, fixed
// executable invocation, never an interpolated script or user-provided value.
func ShellInput(command, script string) string {
	delimiter := "LAZGATE_NODE_SCRIPT"
	for strings.Contains("\n"+script+"\n", "\n"+delimiter+"\n") {
		delimiter += "_"
	}
	return command + " <<'" + delimiter + "'\n" + script + "\n" + delimiter + "\n"
}

// RunPrivilegedSSH supports both initial root access and the retained management
// account used by a reinstallation. The command still travels on stdin.
func RunPrivilegedSSH(ctx context.Context, conn *ssh.Client, script string) (string, error) {
	if script == ReadFirewallSSHConnection {
		return RunSSH(ObservationContext(ctx), conn, script)
	}
	// Mutating RunSSH sessions already become root before acquiring FD 7.
	// A second sudo would close that descriptor while its parent held the
	// lock, causing versioned host procedures to wait on their own caller.
	if conn.User() != "root" && (ctx.Value(observationOnlyKey{}) == true || ctx.Value(hostLockBypassKey{}) == true) {
		script = nodeScriptInput(script)
	}
	return RunSSH(ctx, conn, script)
}
