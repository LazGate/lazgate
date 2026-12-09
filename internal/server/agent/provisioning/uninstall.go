package provisioning

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning/uninstall"

	"golang.org/x/crypto/ssh"
)

// RunUninstall uses a root systemd executor, never the removable VPN agent.
// A durable receipt precedes the result frame. The root executor deletes that
// receipt only after the control plane has persisted the observed result.
func RunUninstall(ctx context.Context, conn *ssh.Client, component uninstall.Component, installation util.UUID) (runErr error) {
	if _, ok := ctx.Value(actionContextKey{}).(actionContext); !ok {
		return errors.New("cleanup requires a durable operation journal")
	}
	script, err := uninstall.CleanupScript(component, installation)
	if err != nil {
		return err
	}
	if marker, ok := ctx.Value(operationMarkerContextKey{}).(operationMarkerContext); ok {
		script = "export LAZGATE_OPERATION_ID=" + util.ShellQuote(marker.ID.String()) + "\nexport LAZGATE_OPERATION_KIND=" + util.ShellQuote(marker.Kind) + "\nexport LAZGATE_OPERATION_MARKER_SOURCE=" + util.ShellQuote(base64.StdEncoding.EncodeToString([]byte(operationMarkerSource))) + "\n" + script
	}
	if replacement := ReinstallationFromContext(ctx); !replacement.Next.IsZero() {
		if !replacement.PriorOperation.IsZero() {
			ancestors, e := json.Marshal(replacement.Ancestors)
			if e != nil {
				return e
			}
			script = "export LAZGATE_REINSTALL_ANCESTORS=" + util.ShellQuote(string(ancestors)) + "\n" + script
			script = "export LAZGATE_REINSTALL_PRIOR_OPERATION=" + util.ShellQuote(replacement.PriorOperation.String()) + "\nexport LAZGATE_REINSTALL_PRIOR_ID=" + util.ShellQuote(replacement.PriorReplacement.String()) + "\n" + script
		}
		script = "export LAZGATE_REINSTALL_NEXT=" + util.ShellQuote(replacement.Next.String()) + "\n" + script
	}
	if lineage, ok := ctx.Value(installationCleanupKey{}).([]ReinstallationOwner); ok {
		raw, e := json.Marshal(lineage)
		if e != nil {
			return e
		}
		script = "export LAZGATE_CLEANUP_LINEAGE=" + util.ShellQuote(string(raw)) + "\n" + script
	}
	unit := "lazgate-cleanup-" + installation.String()
	command := cleanupLaunchCommand(unit, len(script))
	if conn.User() != "root" {
		command = "sudo -n " + command
	}
	details := &sshActionDetails{Host: conn.RemoteAddr().String(), Command: "systemd-run cleanup executor\n" + script}
	finish, err := beginSSHAction(withActionName(ctx, "Clean VPS; preserve node registration"), "root", details)
	if err != nil {
		return err
	}
	defer func() { runErr = errors.Join(runErr, finish(runErr)) }()
	session, err := conn.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()
	stopped := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopped()
	stdout, err := session.StdoutPipe()
	if err != nil {
		return err
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		return err
	}
	defer stdin.Close()
	var stderr sshOutput
	session.Stderr = &stderr
	if err = session.Start(command); err != nil {
		return err
	}
	// Frame the script separately from subsequent ACK messages. The launcher
	// reads exactly this many bytes, leaving stdin available to the executor.
	if _, err = io.WriteString(stdin, script); err != nil {
		return fmt.Errorf("send cleanup script: %w", err)
	}
	var output strings.Builder
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 4096), maxSSHOutput)
	confirmed := false
	type remoteAction struct {
		details *sshActionDetails
		finish  func(error) error
		output  strings.Builder
	}
	var actions []*remoteAction
	defer func() {
		for n := len(actions) - 1; n >= 0; n-- {
			actions[n].details.Output = actions[n].output.String()
			runErr = errors.Join(runErr, actions[n].finish(errors.New("root command result was not received")))
		}
	}()
	for scanner.Scan() {
		line := scanner.Text()
		if output.Len()+len(line)+1 > maxSSHOutput {
			_ = conn.Close()
			return errors.New("cleanup output exceeded capture limit; root receipt retained")
		}
		output.WriteString(line)
		output.WriteByte('\n')
		if command, ok := strings.CutPrefix(line, "LAZGATE_ACTION_BEGIN "); ok {
			detail := &sshActionDetails{Host: details.Host, Command: command}
			complete, e := beginSSHAction(withActionName(CancellationContext(ctx), "VPS cleanup command"), "root", detail)
			if e != nil {
				_ = conn.Close()
				return e
			}
			actions = append(actions, &remoteAction{details: detail, finish: complete})
		} else if status, ok := strings.CutPrefix(line, "LAZGATE_ACTION_EXIT "); ok {
			fields := strings.Fields(status)
			if len(fields) != 2 || len(actions) == 0 {
				_ = conn.Close()
				return errors.New("invalid root action result")
			}
			code, e := strconv.Atoi(fields[0])
			if e != nil {
				return e
			}
			action := actions[len(actions)-1]
			actions = actions[:len(actions)-1]
			action.details.ProcessExitCode = &code
			action.details.Output = action.output.String()
			var actionErr error
			if fields[1] != "1" {
				actionErr = fmt.Errorf("root command exited %d", code)
			}
			if e = action.finish(actionErr); e != nil {
				_ = conn.Close()
				return e
			}
		} else if len(actions) > 0 {
			actions[len(actions)-1].output.WriteString(line + "\n")
		}
		if line == "LAZGATE_CLEANUP_RESULT_V1 success" {
			if confirmed {
				_ = conn.Close()
				return errors.New("duplicate cleanup result")
			}
			details.Output = output.String()
			// This is an observed resource-cleanup result; the final exit code below
			// separately confirms acknowledgement and receipt removal.
			err = finish(nil)
			if err != nil {
				_ = conn.Close()
				return fmt.Errorf("persist cleanup result; receipt retained: %w", err)
			}
			if err = recordCleanupReceipt(ctx, installation); err != nil {
				return err
			}
			if _, err = fmt.Fprintln(stdin, "ACK"); err != nil {
				return err
			}
			confirmed = true
		}
	}
	if err = scanner.Err(); err != nil {
		return err
	}
	err = session.Wait()
	details.Output = output.String()
	details.ErrorOutput = stderr.String()
	details.Truncated = stderr.overflow
	var exit *ssh.ExitError
	if err == nil {
		code := 0
		details.ProcessExitCode = &code
	} else if errors.As(err, &exit) {
		code := exit.ExitStatus()
		details.ProcessExitCode = &code
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("cleanup failed: %w: %s", classifyCommandFailure(err, details.ErrorOutput), executionDiagnostics(ctx, details.ErrorOutput))
	}
	if !confirmed {
		return errors.New("root executor did not provide a confirmed cleanup result")
	}
	return nil
}

type cleanupReceipts interface {
	CleanupReceipt(context.Context, util.UUID, util.UUID) (bool, error)
	RecordCleanupReceipt(context.Context, util.UUID, util.UUID) error
}

// CleanupObserved imports an already received root result. It never authorizes
// another remote mutation or relies on a still-open management SSH connection.
func CleanupObserved(ctx context.Context, installation util.UUID) (bool, error) {
	journal, ok := ctx.Value(actionContextKey{}).(actionContext)
	if !ok {
		return false, nil
	}
	receipts, ok := journal.recorder.(cleanupReceipts)
	if !ok {
		return false, nil
	}
	return receipts.CleanupReceipt(ctx, journal.messageID, installation)
}
func recordCleanupReceipt(ctx context.Context, installation util.UUID) error {
	journal, ok := ctx.Value(actionContextKey{}).(actionContext)
	if !ok {
		return errors.New("cleanup journal unavailable")
	}
	receipts, ok := journal.recorder.(cleanupReceipts)
	if !ok {
		return errors.New("cleanup receipt storage unavailable")
	}
	return receipts.RecordCleanupReceipt(ctx, journal.messageID, installation)
}

// The SSH exec request contains only this fixed launcher and small metadata.
// os.read is deliberately unbuffered: it must not consume the later ACK.
// The service owns the staged file until its shell exits. A disconnected
// launcher must not remove a file that systemd may still be about to open.
const cleanupLauncher = `import os,sys,tempfile,subprocess
remaining=int(sys.argv[1])
unit=sys.argv[2]
fd,path=tempfile.mkstemp(prefix=unit+'-',suffix='.sh',dir='/run')
try:
    with os.fdopen(fd,'wb') as out:
        while remaining:
            data=os.read(0,min(65536,remaining))
            if not data: raise RuntimeError('incomplete cleanup script')
            out.write(data)
            remaining-=len(data)
        out.flush()
        os.fsync(out.fileno())
    runner='trap \'rm -f -- "$1"\' EXIT; /bin/sh "$1"'
    result=subprocess.call(['systemd-run','--quiet','--wait','--pipe','--collect',
        '--unit='+unit,'--property=TimeoutStartSec=30min',
        '/bin/sh','-c',runner,'lazgate-cleanup',path])
except BaseException:
    # Once delivery to systemd was attempted its outcome may be unknown.
    # Retain /run staging in that case; it is safe across a lost SSH channel.
    if remaining:
        os.unlink(path)
    raise
else:
    # Only the service removes staging: a failing systemd-run may have lost
    # its connection after successful delivery. Orphans remain private in /run.
    sys.exit(result)
`

func cleanupLaunchCommand(unit string, size int) string {
	return "python3 -c " + util.ShellQuote(cleanupLauncher) + " " + strconv.Itoa(size) + " " + util.ShellQuote(unit)
}
