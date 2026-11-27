package masque

import (
	"context"
	"errors"
	commonpb "laz/generated/nodeproto/agentcommon"
	pb "laz/generated/nodeproto/masque"
	agentcommon "laz/internal/agent/common"
	"laz/internal/agent/common/configfile"
	"laz/internal/agent/masque/native"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
)

type configuration struct {
	nodeID util.UUID
	client *native.Client
}

func (c configuration) EditServerConfig(ctx context.Context, command *pb.EditServerConfig) *commonpb.ServerConfigApplyResult {
	r := &commonpb.ServerConfigApplyResult{Status: "rejected"}
	if command == nil {
		r.Error = "MASQUE configuration command is required"
		return r
	}
	r.NodeId, r.DesiredRevision = command.GetNodeId(), command.GetRevision()
	nodeID, nodeErr := protocol.FromProtoUUID(command.GetNodeId())
	if nodeErr != nil || c.nodeID.IsZero() || nodeID != c.nodeID || command.GetRevision() == 0 || command.GetServerConfig() == nil || c.client == nil {
		r.Error = "invalid MASQUE configuration command"
		return r
	}
	s := command.GetServerConfig()
	if err := c.client.ApplyConfiguration(ctx, s.GetSettingsJson(), s.GetEndpointHost(), s.GetOutgoingIpv6()); err != nil {
		r.Status = "failed"
		r.Error = err.Error()
		phase := commonpb.ServerConfigFailure_VALIDATE
		if errors.Is(err, configfile.ErrRestore) {
			phase = commonpb.ServerConfigFailure_RESTORE
		}
		r.Failure = agentcommon.ConfigFailure(phase, 0, err)
		return r
	}
	r.Status = "applied"
	r.AppliedRevision = command.GetRevision()
	return r
}
