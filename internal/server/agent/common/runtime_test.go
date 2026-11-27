package common

import (
	"context"
	"testing"

	pb "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/diagnostics"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
)

type diagnosticRequester struct{ text string }

func (d diagnosticRequester) RequestRuntime(_ context.Context, _ util.UUID, _ util.UUID, _ string, cmd *pb.RuntimeCommand) (*pb.AgentMessage, error) {
	return &pb.AgentMessage{Type: protocol.RuntimeDiagnosticResult, RuntimeCommandResult: &pb.RuntimeCommandResult{CommandId: cmd.Id, Status: "ok", Message: d.text}}, nil
}
func TestDiagnosticRedactsRemoteOutput(t *testing.T) {
	for _, command := range []string{protocol.CollectLogs, protocol.DumpStreams} {
		message, err := Diagnostic(context.Background(), diagnosticRequester{text: "Authorization: canary"}, util.New(), command)
		if err != nil || message != diagnostics.Redacted {
			t.Fatal("unsafe diagnostic", err)
		}
		message, err = Diagnostic(context.Background(), diagnosticRequester{text: "service running"}, util.New(), command)
		if err != nil || message != "service running" {
			t.Fatal("safe diagnostic lost", err)
		}
	}
}
