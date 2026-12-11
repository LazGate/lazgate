package common

import (
	"context"
	"errors"
	"testing"
	"time"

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

type controlProbeRequester func(context.Context, util.UUID, util.UUID, string, *pb.RuntimeCommand) (*pb.AgentMessage, error)

func (f controlProbeRequester) RequestRuntime(ctx context.Context, node, id util.UUID, kind string, cmd *pb.RuntimeCommand) (*pb.AgentMessage, error) {
	return f(ctx, node, id, kind, cmd)
}

func TestManagementExchangeRequiresFreshAgentResponse(t *testing.T) {
	node, installation := util.New(), util.New()
	var previous util.UUID
	stale := false
	requester := controlProbeRequester(func(ctx context.Context, n, id util.UUID, kind string, cmd *pb.RuntimeCommand) (*pb.AgentMessage, error) {
		if ctx.Value(expectedInstallationKey{}) != installation || n != node || id.IsZero() || id == previous ||
			protocol.UUIDValue(cmd.GetId()) != id || kind != protocol.RuntimeDiagnostic || cmd.GetType() != protocol.InspectAddresses {
			t.Fatal("diagnostic was not bound to a fresh request and installation")
		}
		reply := id
		if stale {
			reply = previous
		}
		previous = id
		return &pb.AgentMessage{Type: protocol.RuntimeDiagnosticResult, RuntimeCommandResult: &pb.RuntimeCommandResult{CommandId: protocol.ToProtoUUID(reply), Status: "ok", Message: `{"inventory":[]}`}}, nil
	})
	if err := VerifyManagementExchange(t.Context(), requester, node, installation); err != nil {
		t.Fatal(err)
	}
	stale = true
	if err := VerifyManagementExchange(t.Context(), requester, node, installation); err == nil {
		t.Fatal("accepted replayed reply")
	}
	hub := NewStreamHub[int, int]()
	other := NewStreamNode[int, int](node, util.New(), nil, 1, 1)
	hub.Register(node, other)
	ctx, cancel := context.WithTimeout(context.WithValue(t.Context(), expectedInstallationKey{}, installation), time.Second)
	defer cancel()
	if _, err := hub.Request(ctx, node, util.New(), 1); !errors.Is(err, ErrAgentSessionReplaced) {
		t.Fatalf("wrong installation: %v", err)
	}
	if len(other.send) > 0 {
		t.Fatal("request sent to another installation")
	}
}
