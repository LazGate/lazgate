package common

import (
	"errors"
	"fmt"
	"syscall"
	"testing"

	pb "laz/generated/nodeproto/agentcommon"
)

func TestConfigFailurePreservesPhaseAndPort(t *testing.T) {
	err := ConfigPhaseError(pb.ServerConfigFailure_APPLY_INTERFACE, fmt.Errorf("bind: %w", syscall.EADDRINUSE))
	got := ConfigFailure(pb.ServerConfigFailure_VALIDATE, 51998, err)
	if got.GetPhase() != pb.ServerConfigFailure_APPLY_INTERFACE || got.GetCause() != pb.ServerConfigFailure_PORT_IN_USE || got.GetUdpPort() != 51998 {
		t.Fatalf("unexpected result: %v", got)
	}
}

func TestConfigFailureDoesNotTreatUnknownSaveErrorAsBadInput(t *testing.T) {
	err := ConfigPhaseError(pb.ServerConfigFailure_SAVE_BOOT, errors.New("unexpected write failure"))
	got := ConfigFailure(pb.ServerConfigFailure_VALIDATE, 51820, err)
	if got.GetPhase() != pb.ServerConfigFailure_SAVE_BOOT || got.GetCause() != pb.ServerConfigFailure_CAUSE_UNSPECIFIED || got.GetUdpPort() != 0 {
		t.Fatalf("unexpected result: %v", got)
	}
}
