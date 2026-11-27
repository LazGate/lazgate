package hysteria

import (
	"context"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/common/ddns"
	"testing"
)

type dnsWaitingInstaller struct{}

func (dnsWaitingInstaller) ExecuteHysteriaStep(context.Context, string, InstallState) (StepResult, error) {
	return StepResult{}, ddns.ErrDNSPending
}
func TestHysteriaDDNSWaitIsRetryable(t *testing.T) {
	state := InstallState{Input: InstallInput{DDNS: &ddns.Installation{EntryID: util.New(), Subdomain: "silver-comet", IPMode: "dual", IPv4: "auto", IPv6: "auto"}}}
	msg := NewHysteriaInstallMessage(util.New(), state)
	if msg.Type != StepTypeAddresses {
		t.Fatal(msg.Type)
	}
	handler := HysteriaInstallHandler{Installer: dnsWaitingInstaller{}}
	result, err := handler.Handle(context.Background(), msg)
	if !errors.Is(err, ddns.ErrDNSPending) || result.RetryAt.IsZero() || len(result.Next) != 0 {
		t.Fatal(result, err)
	}
	reason := "DDNS: не удалось определить публичный IPv6. Укажите адрес явно или выберите только IPv4"
	if hysteriaInstallFailure(StepTypeAddresses, reason) != reason {
		t.Fatal("lost actionable DDNS error")
	}
	plain := NewHysteriaInstallMessage(util.New(), InstallState{})
	if plain.Type != StepTypeInstallDetect {
		t.Fatal("changed non-DDNS install")
	}
}
