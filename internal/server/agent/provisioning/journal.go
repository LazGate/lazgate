package provisioning

import (
	"context"
	"errors"
	"laz/internal/common/firewall"
	"laz/internal/common/hostfirewall"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"laz/internal/common/diagnostics"
	"laz/internal/common/util"
	"laz/internal/server/common/ddns"
)

// Action stores filtered execution evidence. API status is distinct from a shell exit code.
type Action struct {
	AttemptID    util.UUID `json:"attempt_id,omitempty"`
	FullOutput   bool      `json:"full_output,omitempty"`
	Kind         string    `json:"kind,omitempty"`
	HTTPStatus   int       `json:"http_status,omitempty"`
	Host         string    `json:"host,omitempty"`
	Command      string    `json:"command,omitempty"`
	Output       string    `json:"output,omitempty"`
	Truncated    bool      `json:"truncated,omitempty"`
	Name         string    `json:"name"`
	ID           util.UUID `json:"id"`
	Step         string    `json:"step"`
	Executor     string    `json:"executor"`
	State        string    `json:"state"`
	StartedAtMS  int64     `json:"started_at_ms"`
	FinishedAtMS int64     `json:"finished_at_ms,omitempty"`
	ExitCode     *int      `json:"exit_code,omitempty"`
}

type ActionRecorder interface {
	RecordAction(context.Context, util.UUID, Action) error
}

// ActionEvent is an immutable portion of already-masked executor evidence.
// Sequence numbers are scoped to one operation; they are never reused.
type ActionEvent struct {
	Sequence int64  `json:"sequence"`
	Action   Action `json:"action"`
	Output   string `json:"output"`
}
type ActionBatch struct {
	Through int64         `json:"through"`
	Events  []ActionEvent `json:"events"`
	More    bool          `json:"more"`
}
type ActionBatchRecorder interface {
	RecordActionBatch(context.Context, util.UUID, util.UUID, ActionBatch) error
}

type actionContext struct {
	recorder  ActionRecorder
	messageID util.UUID
	step      string
}
type actionContextKey struct{}
type actionNameKey = hostfirewall.ActionNameKey
type observationOnlyKey = hostfirewall.ObservationOnlyKey

// ObservationContext reads durable executor state without recording each poll as
// a new remote action. The caller imports the original stable action identities.
func ObservationContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, observationOnlyKey{}, true)
}

func WithActionName(ctx context.Context, name string) context.Context {
	return withActionName(ctx, name)
}

// Names are static descriptions supplied by the installer, never shell text.
func withActionName(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, actionNameKey{}, name)
}

// The message identifier binds actions to the journal's active operation, even
// before a node exists. Each attempt receives a separate action identifier.
func WithActionRecorder(ctx context.Context, recorder ActionRecorder, messageID util.UUID, step string) context.Context {
	ctx = context.WithValue(ctx, actionContextKey{}, actionContext{recorder, messageID, step})
	return ddns.WithObserver(ctx, func(ctx context.Context, method, host, path string) (func(int, error) error, error) {
		if err := CheckInstallationCancellation(ctx); err != nil {
			return nil, err
		}
		action := Action{ID: util.New(), Kind: "http", Name: "DNS provider API", Step: step, Executor: "Panel", Host: host, Command: method + " " + path, State: "running", StartedAtMS: time.Now().UnixMilli()}
		if err := recorder.RecordAction(ctx, messageID, action); err != nil {
			return nil, err
		}
		return func(status int, err error) error {
			action.HTTPStatus = status
			if err != nil {
				action.Output = executionDiagnostics(ctx, err.Error())
			}
			action.FinishedAtMS = time.Now().UnixMilli()
			action.State = "done"
			if err != nil || status >= 400 {
				action.State = "failed"
			}
			persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			return recorder.RecordAction(persist, messageID, action)
		}, nil
	})
}

type sshActionDetails struct {
	TrafficUnobserved           bool
	Kind, Host, Command, Output string
	ErrorOutput                 string
	Truncated                   bool
	ProcessExitCode             *int
	preview                     func(string, string)
}

// RecordFirewallRollback persists the rollback cause before package work may
// fail or suspend the operation. Redelivery of the same outcome is idempotent.
func RecordFirewallRollback(ctx context.Context, operation util.UUID, cause string) error {
	journal, ok := ctx.Value(actionContextKey{}).(actionContext)
	if !ok {
		return nil
	}
	now := time.Now().UnixMilli()
	output := executionDiagnostics(ctx, cause)
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return journal.recorder.RecordAction(persist, journal.messageID, Action{
		ID: operation.Derive("install/ufw/" + output), Name: "UFW changes rolled back",
		Kind: "check", Step: journal.step, Executor: "Panel", State: "done",
		Output: output, StartedAtMS: now, FinishedAtMS: now,
	})
}

// RecordFirewallResult attaches verified firewall evidence to the current step.
func RecordFirewallResult(ctx context.Context, name string, entry firewall.PlanEntry) error {
	journal, ok := ctx.Value(actionContextKey{}).(actionContext)
	if !ok {
		return nil
	}
	name += " - " + entry.Flow.String()
	output := entry.Reason
	now := time.Now().UnixMilli()
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return journal.recorder.RecordAction(persist, journal.messageID, Action{
		ID:   journal.messageID.Derive(journal.step + "/" + name + "/" + output),
		Name: name, Kind: "check", Step: journal.step, Executor: "Panel", State: "done",
		Output: executionDiagnostics(ctx, output), StartedAtMS: now, FinishedAtMS: now,
	})
}

func beginSSHAction(ctx context.Context, executor string, details ...*sshActionDetails) (func(error) error, error) {
	if ctx.Value(observationOnlyKey{}) == true {
		return func(error) error { return nil }, nil
	}
	journal, ok := ctx.Value(actionContextKey{}).(actionContext)
	if !ok {
		return func(error) error { return nil }, nil
	}
	if journal.step != "install.system_packages" {
		if err := CheckInstallationCancellation(ctx); err != nil {
			return nil, err
		}
	}
	name, _ := ctx.Value(actionNameKey{}).(string)
	if name == "" {
		name = "SSH command"
	}
	action := Action{Kind: "ssh", Name: name, ID: util.New(), Step: journal.step, Executor: executor, State: "running", StartedAtMS: time.Now().UnixMilli()}
	if len(details) > 0 {
		if details[0].Kind != "" {
			action.Kind = details[0].Kind
		}
		action.Host = details[0].Host
		if action.Kind == "ssh.script" || action.Kind == "ssh.python" {
			// Generated lifecycle source has a separate stdin frame for credentials.
			action.Command = diagnostics.FullOutput(details[0].Command)
		} else {
			secrets, _ := ctx.Value(diagnosticSecretsKey{}).([]string)
			action.Command = maskOpaque(diagnostics.FullOutput(details[0].Command, secrets...))
		}
	}
	if err := journal.recorder.RecordAction(ctx, journal.messageID, action); err != nil {
		return nil, err
	}
	if len(details) > 0 {
		last := ""
		details[0].preview = func(stdout, stderr string) {
			preview := action
			preview.Output = sshJournalOutput(ctx, stdout, stderr)
			preview.Truncated = strings.Contains(preview.Output, "\n...<middle omitted>...\n")
			if preview.Output == last {
				return
			}
			writeCtx, cancel := context.WithTimeout(ctx, time.Second)
			defer cancel()
			if journal.recorder.RecordAction(writeCtx, journal.messageID, preview) == nil {
				last = preview.Output
			}
		}
	}
	return func(runErr error) error {
		if len(details) > 0 {
			action.Truncated = details[0].Truncated
			if action.Truncated {
				action.Output = "Output exceeded the capture limit; omitted"
			} else {
				// Filter the output itself, not the command's vocabulary. A script
				// that writes encoded files can also emit useful diagnostics.
				action.Output = sshJournalOutput(ctx, details[0].Output, details[0].ErrorOutput)
				action.Truncated = strings.Contains(action.Output, "\n...<middle omitted>...\n")
			}
		}
		if runErr != nil && action.Output == "" {
			action.Output = executionDiagnostics(ctx, runErr.Error())
		}
		action.FinishedAtMS = time.Now().UnixMilli()
		action.State = "failed"
		var exit *ssh.ExitError
		switch {
		case len(details) > 0 && details[0].TrafficUnobserved:
			action.State = "unobserved"
		case runErr == nil:
			code := 0
			action.ExitCode, action.State = &code, "done"
		case errors.As(runErr, &exit) && exit.ExitStatus() >= 0:
			code := exit.ExitStatus()
			action.ExitCode = &code
		case errors.Is(runErr, context.Canceled), errors.Is(runErr, context.DeadlineExceeded):
			action.State = "interrupted"
		}
		if len(details) > 0 && details[0].ProcessExitCode != nil {
			action.ExitCode = details[0].ProcessExitCode
		}
		// Persist cancellation too, without extending the remote command lifetime.
		persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return journal.recorder.RecordAction(persistCtx, journal.messageID, action)
	}, nil
}

func sshJournalOutput(ctx context.Context, stdout, stderr string) string {
	output := maskedExecutionLines(ctx, stdout)
	if stderr != "" {
		if output != "" {
			output += "\n"
		}
		output += maskedExecutionLines(ctx, stderr)
	}
	return diagnostics.Output(output)
}

type cancellationBypassKey struct{}

// Cancellation itself must be allowed to inspect a remote job without launching
// new provisioning work. Callers use this only for cancellation probes.
func CancellationContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, cancellationBypassKey{}, true)
}
func CheckInstallationCancellation(ctx context.Context) error {
	journal, ok := ctx.Value(actionContextKey{}).(actionContext)
	if !ok || ctx.Value(cancellationBypassKey{}) == true {
		return nil
	}
	control, ok := journal.recorder.(interface {
		InstallationCancelled(context.Context, util.UUID) (bool, error)
	})
	if !ok {
		return nil
	}
	requested, err := control.InstallationCancelled(ctx, journal.messageID)
	if err != nil {
		return err
	}
	if requested {
		return errors.New("installation cancellation requested")
	}
	return nil
}

// CurrentMessageID is execution routing metadata for common orchestration hooks.
func CurrentMessageID(ctx context.Context) util.UUID {
	journal, _ := ctx.Value(actionContextKey{}).(actionContext)
	return journal.messageID
}
