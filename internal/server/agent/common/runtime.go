package common

import (
	"context"
	"errors"
	"time"

	pb "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/diagnostics"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
)

type RuntimeRequester interface {
	RequestRuntime(context.Context, util.UUID, util.UUID, string, *pb.RuntimeCommand) (*pb.AgentMessage, error)
}

func Diagnostic(ctx context.Context, requester RuntimeRequester, nodeID util.UUID, kind string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	id := util.New()
	deadline, _ := ctx.Deadline()
	command := &pb.RuntimeCommand{Id: protocol.ToProtoUUID(id), Type: kind, IssuedMs: time.Now().UnixMilli(), ExpiresMs: deadline.UnixMilli()}
	response, err := requester.RequestRuntime(ctx, nodeID, id, protocol.RuntimeDiagnostic, command)

	if err != nil {
		return "", err
	}
	result := response.GetRuntimeCommandResult()
	commandID, decodeErr := protocol.FromProtoUUID(result.GetCommandId())
	if decodeErr != nil || response.GetType() != protocol.RuntimeDiagnosticResult || commandID != id || result.GetStatus() != "ok" {
		return "", errors.New("diagnostic request failed")
	}
	return diagnostics.Text(result.GetMessage()), nil
}
