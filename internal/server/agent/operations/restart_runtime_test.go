package operations

import (
	"context"
	"testing"
	"time"

	pb "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
	agentcommon "laz/internal/server/agent/common"
	"laz/internal/server/common/model"
)

type restartRequesterFunc func(context.Context, util.UUID, util.UUID, string, *pb.RuntimeCommand) (*pb.AgentMessage, error)

func (f restartRequesterFunc) RequestRuntime(ctx context.Context, node, id util.UUID, kind string, command *pb.RuntimeCommand) (*pb.AgentMessage, error) {
	return f(ctx, node, id, kind, command)
}

func TestRestartRoutesByNodeType(t *testing.T) {
	for _, tc := range []struct {
		name, command  string
		nodeType, want model.NodeType
	}{
		{"hysteria", protocol.RestartVPN, model.NodeTypeNativeHy2, model.NodeTypeNativeHy2},
		{"amnezia", protocol.RestartVPN, model.NodeTypeNativeAmneziaWG, model.NodeTypeNativeAmneziaWG},
		{"masque", protocol.RestartVPN, model.NodeTypeNativeMasque, model.NodeTypeNativeMasque},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := RestartPayload{ID: util.New(), NodeID: util.New(), Command: tc.command, NodeType: tc.nodeType, Deadline: time.Now().Add(time.Minute)}
			calls := 0
			requesters := map[model.NodeType]agentcommon.RuntimeRequester{}
			for _, nodeType := range []model.NodeType{model.NodeTypeNativeHy2, model.NodeTypeNativeAmneziaWG, model.NodeTypeNativeMasque} {
				requesters[nodeType] = restartRequesterFunc(func(_ context.Context, node, id util.UUID, kind string, command *pb.RuntimeCommand) (*pb.AgentMessage, error) {
					calls++
					if nodeType != tc.want || node != p.NodeID || id != p.ID || kind != "runtime_command" || command.Type != tc.command || command.ExpiresMs != p.Deadline.UnixMilli() {
						t.Fatalf("incorrect route or command: %s %+v", nodeType, command)
					}
					return &pb.AgentMessage{RuntimeCommandResult: &pb.RuntimeCommandResult{CommandId: command.Id, Status: "ok"}}, nil
				})
			}
			reason, err := NewRestartHandler(requesters)(context.Background(), p)
			if reason != "" || err != nil || calls != 1 {
				t.Fatalf("%s %v calls=%d", reason, err, calls)
			}
		})
	}
}
