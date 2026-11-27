package operations

import (
	"strings"
	"testing"

	pb "laz/generated/nodeproto/agentcommon"
)

func TestSettingsFailureMessageUsesOnlySafeFields(t *testing.T) {
	result := &pb.ServerConfigApplyResult{Error: "command output includes private-key=test-secret",
		Failure: &pb.ServerConfigFailure{Phase: pb.ServerConfigFailure_APPLY_INTERFACE, Cause: pb.ServerConfigFailure_PORT_IN_USE, UdpPort: 51998}}
	message := settingsFailureMessage(result)
	if !strings.Contains(message, "UDP-порт 51998 уже занят") || !strings.Contains(message, "интерфейса AmneziaWG") || strings.Contains(message, "test-secret") {
		t.Fatalf("unexpected public reason: %s", message)
	}
	result.Failure = &pb.ServerConfigFailure{Phase: pb.ServerConfigFailure_SAVE_BOOT}
	message = settingsFailureMessage(result)
	if !strings.Contains(message, "Сохранение конфигурации запуска") || strings.Contains(message, "test-secret") {
		t.Fatalf("unexpected fallback reason: %s", message)
	}
}

func TestSettingsFailureMessageSupportsLegacyAgent(t *testing.T) {
	result := &pb.ServerConfigApplyResult{Error: "endpoint is not covered by the local TLS certificate: internal detail"}
	if got := settingsFailureMessage(result); got != "TLS-сертификат не покрывает публичный домен" {
		t.Fatalf("unexpected legacy reason: %s", got)
	}
}
