package provisioning

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning/uninstall"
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
	unit := "lazgate-cleanup-" + installation.String()
	command := "systemd-run --quiet --wait --pipe --collect --unit=" + ShellQuote(unit) + " --property=TimeoutStartSec=30min /bin/sh -c " + ShellQuote(script)
	if conn.User() != "root" {
		command = "sudo -n " + command
	}
	details := &sshActionDetails{Host: conn.RemoteAddr().String(), Command: command}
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
		return fmt.Errorf("cleanup failed: %w: %s", err, executionDiagnostics(ctx, details.ErrorOutput))
	}
	if !confirmed {
		return errors.New("root executor did not provide a confirmed cleanup result")
	}
	return nil
}
