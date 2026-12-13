package provisioning

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"laz/internal/server/common/ddns"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"laz/internal/common/util"
)

type memoryActionRecorder struct {
	actions []Action
	fail    bool
}

func (r *memoryActionRecorder) RecordAction(ctx context.Context, _ util.UUID, a Action) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.fail {
		return errors.New("journal unavailable")
	}
	r.actions = append(r.actions, a)
	return nil
}

func TestSSHActionRecordsExitAndSafeOutputFromSensitiveScript(t *testing.T) {
	for _, code := range []uint32{0, 27} {
		t.Run(string(rune('a'+code)), func(t *testing.T) {
			cfg, _ := sshTestServer(t, func(channels <-chan ssh.NewChannel) {
				for next := range channels {
					channel, requests, err := next.Accept()
					if err != nil {
						return
					}
					go func() {
						defer channel.Close()
						for req := range requests {
							if req.Type != "exec" {
								req.Reply(false, nil)
								continue
							}
							req.Reply(true, nil)
							io.Copy(io.Discard, channel)
							// A secret split across wire writes must not appear in persisted metadata.
							io.WriteString(channel, "unlabelled-")
							io.WriteString(channel, "canary\npackage installation completed\n")
							io.WriteString(channel.Stderr(), "systemd: Permission denied\npassword=split-")
							io.WriteString(channel.Stderr(), "stderr-canary\nFailed to start agent.service\n")
							channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{code}))
							return
						}
					}()
				}
			})
			conn, err := DialSSH(context.Background(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			r := &memoryActionRecorder{}
			ctx := WithActionRecorder(WithExecutionSecrets(context.Background(), []byte(`{"password":"unlabelled-canary"}`)), r, util.New(), "install.test")
			out, err := RunSSH(ctx, conn, "password=script-canary\nprintf '%s' encoded | base64 -d > /tmp/config\n")
			if out != "unlabelled-canary\npackage installation completed\n" || (err != nil) != (code != 0) {
				t.Fatalf("unexpected result: %v", err)
			}
			if len(r.actions) != 2 || r.actions[0].State != "running" || r.actions[1].ExitCode == nil || *r.actions[1].ExitCode != int(code) {
				t.Fatalf("actions: %+v", r.actions)
			}
			raw, _ := json.Marshal(r.actions)
			if strings.Contains(string(raw), "canary") {
				t.Fatal("credential persisted")
			}
			if !strings.Contains(r.actions[1].Output, "package installation completed") || !strings.Contains(r.actions[1].Output, "systemd: Permission denied") || !strings.Contains(r.actions[1].Output, "Failed to start agent.service") {
				t.Fatal("safe stderr diagnostics suppressed")
			}
			if r.actions[0].ID != r.actions[1].ID {
				t.Fatal("completion lost identity")
			}
		})
	}
}

func TestActionCancellationIsSavedWithoutInventedExitCode(t *testing.T) {
	r := &memoryActionRecorder{}
	ctx, cancel := context.WithCancel(WithActionRecorder(context.Background(), r, util.New(), "install.test"))
	finish, err := beginSSHAction(ctx, "management")
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if err = finish(ctx.Err()); err != nil {
		t.Fatal(err)
	}
	if len(r.actions) != 2 || r.actions[1].State != "interrupted" || r.actions[1].ExitCode != nil {
		t.Fatalf("actions: %+v", r.actions)
	}
}

func TestActionStartFailurePreventsExecution(t *testing.T) {
	ctx := WithActionRecorder(context.Background(), &memoryActionRecorder{fail: true}, util.New(), "install.test")
	if finish, err := beginSSHAction(ctx, "management"); err == nil || finish != nil {
		t.Fatal("execution allowed without durable start")
	}
}

type actionHTTPTransport func(*http.Request) (*http.Response, error)

func (f actionHTTPTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestDNSActionsReportHTTPWithoutCredentials(t *testing.T) {
	previous := http.DefaultTransport
	http.DefaultTransport = actionHTTPTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 403, Body: io.NopCloser(strings.NewReader(`{"token":"never-save-this"}`)), Header: make(http.Header), Request: r}, nil
	})
	defer func() { http.DefaultTransport = previous }()
	recorder := &memoryActionRecorder{}
	ctx := WithActionRecorder(context.Background(), recorder, util.New(), "install.dns")
	_, _ = ddns.NewDynv6().Zones(ctx, "never-save-this")
	if len(recorder.actions) != 2 {
		t.Fatal("missing request lifecycle")
	}
	last := recorder.actions[1]
	if last.Kind != "http" || last.HTTPStatus != 403 || last.ExitCode != nil || last.State != "failed" {
		t.Fatal(last)
	}
	raw, _ := json.Marshal(recorder.actions)
	if strings.Contains(string(raw), "never-save-this") {
		t.Fatal("provider credentials entered journal")
	}
}

func TestSensitiveScriptPreservesDiagnosticsAroundSecretOutput(t *testing.T) {
	recorder := &memoryActionRecorder{}
	ctx := WithActionRecorder(WithExecutionSecrets(context.Background(), []byte(`{"token":"short-canary"}`)), recorder, util.New(), "install.test")
	details := &sshActionDetails{Command: "printf encoded | base64 -d > node.key", Output: "Preparing files\nshort-canary\n-----BEGIN PRIVATE KEY-----\nprivate-canary\n-----END PRIVATE KEY-----\n" + strings.Repeat("a", 64) + "\nFiles ready\n"}
	finish, err := beginSSHAction(ctx, "root", details)
	if err != nil {
		t.Fatal(err)
	}
	if err = finish(nil); err != nil {
		t.Fatal(err)
	}
	output := recorder.actions[1].Output
	if strings.Contains(output, "canary") || strings.Contains(output, strings.Repeat("a", 64)) || !strings.Contains(output, "Preparing files") || !strings.Contains(output, "Files ready") {
		t.Fatal("incorrect diagnostic filtering", output)
	}
}

func TestSSHJournalLiveLines(t *testing.T) {
	rec := &memoryActionRecorder{}
	ctx := WithActionRecorder(context.Background(), rec, util.New(), "install")
	ctx = WithExecutionSecrets(ctx, []byte(`{"password":"secret-first\nsecret-second"}`))
	d := &sshActionDetails{}
	finish, err := beginSSHAction(ctx, "root", d)
	if err != nil {
		t.Fatal(err)
	}
	var out, stderr sshOutput
	_, _ = out.Write([]byte("ready\nsecret-first\nunfinished"))
	seen := make(chan struct{}, 1)
	stop := observeSSHOutput(ctx, &out, &stderr, func(o, e string) {
		d.preview(o, e)
		select {
		case seen <- struct{}{}:
		default:
		}
	})
	select {
	case <-seen:
	case <-time.After(5 * time.Second):
		stop()
		t.Fatal("no live output")
	}
	stop()
	d.Output = out.String()
	if err := finish(nil); err != nil {
		t.Fatal(err)
	}
	if len(rec.actions) != 3 {
		t.Fatalf("expected start, preview and completion; got %d", len(rec.actions))
	}
	progress, end := rec.actions[1], rec.actions[2]
	if progress.ID != end.ID || progress.State != "running" || end.State != "done" || !strings.Contains(progress.Output, "ready") || strings.Contains(progress.Output, "secret-first") || strings.Contains(progress.Output, "unfinished") || !strings.Contains(end.Output, "unfinished") {
		t.Fatal("incorrect live or terminal output")
	}
}

func TestCleanupOutputBoundaryAndServiceNames(t *testing.T) {
	prefix, frame, ok := splitCleanupExit("installedLAZGATE_ACTION_EXIT 0 1")
	if !ok || prefix != "installed" || frame != "LAZGATE_ACTION_EXIT 0 1" {
		t.Fatal(prefix, frame)
	}
	if _, _, ok := splitCleanupExit("message LAZGATE_ACTION_EXIT 0 1 extra"); ok {
		t.Fatal("accepted malformed frame")
	}
	unit := "lazgate-stage-" + util.New().String() + "-install.service"
	if executionText(context.Background(), unit) != unit {
		t.Fatal("service name masked")
	}
	if strings.Contains(executionText(context.Background(), unit+strings.Repeat("x", 50)), "xxxxxxxx") {
		t.Fatal("opaque token exposed")
	}
}
