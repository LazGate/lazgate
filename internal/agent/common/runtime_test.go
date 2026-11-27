package common

import (
	"context"
	"errors"
	pb "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
	"strings"
	"testing"
	"time"
)

func TestCommandExecutorValidationAndResults(t *testing.T) {
	for _, tc := range []struct {
		name, command, status, message, failure string
		nilCommand, expired, unavailable        bool
		err                                     error
	}{
		{name: "nil", nilCommand: true, status: "error", failure: "empty command"},
		{name: "expired before unavailable", command: protocol.RestartVPN, expired: true, unavailable: true, status: "skipped", failure: "command expired"},
		{name: "unavailable", command: protocol.RestartVPN, unavailable: true, status: "unsupported", failure: "unavailable"},
		{name: "unknown", command: "unknown", status: "unsupported", failure: "unsupported"},
		{name: "restart", command: protocol.RestartVPN, status: "ok", message: "done"},
		{name: "logs", command: protocol.CollectLogs, status: "ok", message: "<redacted>"},
		{name: "error", command: protocol.RestartVPN, status: "error", failure: "<redacted>", err: errors.New("Authorization: sensitive")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			executor := &CommandExecutor{UnsupportedMessage: "unsupported", Handlers: map[string]RuntimeHandler{
				protocol.RestartVPN:  func(context.Context) (string, error) { calls++; return " done \n", tc.err },
				protocol.CollectLogs: func(context.Context) (string, error) { calls++; return "Password: sensitive", nil },
			}}
			if tc.unavailable {
				executor.UnavailableMessage = "unavailable"
			}
			id := protocol.ToProtoUUID(util.New())
			command := &pb.RuntimeCommand{Id: id, Type: tc.command}
			if tc.expired {
				command.ExpiresMs = time.Now().Add(-time.Second).UnixMilli()
			}
			if tc.nilCommand {
				command = nil
			}
			result := executor.Execute(context.Background(), command)
			if result.Status != tc.status || result.Message != tc.message || result.Error != tc.failure {
				t.Fatalf("%+v", result)
			}
			if !tc.nilCommand && protocol.UUIDValue(result.CommandId) != protocol.UUIDValue(id) {
				t.Fatal("command ID lost")
			}
			wantCalls := 0
			if tc.status == "ok" || tc.err != nil {
				wantCalls = 1
			}
			if calls != wantCalls {
				t.Fatalf("calls=%d want %d", calls, wantCalls)
			}
		})
	}
}

func TestSanitizeMessage(t *testing.T) {
	for _, marker := range []string{"PrivateKey", "private_key", "PresharedKey", "HeaderProtectionKey", "header_protection_key", "header-protection-key", "header protection key", "token", "secret", "password", "passwd", "Authorization", "env"} {
		// Scan the full output before truncation so a later marker also protects it.
		if got := SanitizeMessage(strings.Repeat("x", 8100) + "\n" + marker + "=sensitive"); got != "<redacted>" {
			t.Fatalf("marker %s was not hidden", marker)
		}
	}
	if got := SanitizeMessage(" \nservice restarted\n "); got != "service restarted" {
		t.Fatal(got)
	}
	if got := SanitizeMessage(strings.Repeat("x", 8001)); got != strings.Repeat("x", 8000)+"...<truncated>" {
		t.Fatal("unexpected truncation")
	}
}
