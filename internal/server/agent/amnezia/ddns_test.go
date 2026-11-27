package amnezia

import (
	"context"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/common/ddns"
	"strings"
	"testing"
	"time"
)

func TestAWGDDNSSteps(t *testing.T) {
	in := &ddns.Installation{EntryID: util.New(), Subdomain: "silver-comet", IPMode: "dual", IPv4: "auto", IPv6: "auto"}
	state := AWGState{Input: AWGInstallInput{DDNS: in}, Deadline: time.Now().Add(time.Hour)}
	msg := NewAWGInstallMessage(util.New(), state)
	if msg.Type != "awg.install.addresses" {
		t.Fatal(msg.Type)
	}
	i := &Installer{awgExecute: func(_ context.Context, _ AWGState, command string) (string, error) {
		if command != "ip -j address show scope global" {
			t.Fatal(command)
		}
		return `[{"addr_info":[{"scope":"global","local":"8.8.8.8"}]}]`, nil
	}}
	handler := AWGInstallHandler{Installer: i}
	r, err := handler.Handle(context.Background(), msg)
	if err != nil || !strings.Contains(r.PublicReason, "IPv6") || len(r.Next) != 0 {
		t.Fatal(r, err)
	}
	handler.Installer = awgStepExecutor(func(context.Context, string, AWGState) (AWGStepResult, error) {
		return AWGStepResult{}, ddns.ErrDNSPending
	})
	r, err = handler.Handle(context.Background(), msg)
	if !errors.Is(err, ddns.ErrDNSPending) || r.RetryAt.IsZero() || len(r.Next) != 0 {
		t.Fatal(r, err)
	}
}
