package common

import (
	"context"
	"errors"
	"fmt"
	"google.golang.org/protobuf/proto"
	"log/slog"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	commonproto "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/diagnostics"
	protocol "laz/internal/common/protocol"
	"laz/internal/common/queue"
	"laz/internal/common/util"
)

type AgentServerHandler[ManifestResp any] interface {
	BuildAuthManifestResponse(context.Context, *commonproto.AuthManifestRequest) ManifestResp
}

type AgentServerTelemetry[Resp any] interface {
	HandleHeartbeat(context.Context, *StreamNode[*commonproto.AgentMessage, *Resp], *commonproto.Heartbeat)
	HandleOnline(context.Context, *StreamNode[*commonproto.AgentMessage, *Resp], *commonproto.OnlineReport)
	HandleUsageBatch(context.Context, *StreamNode[*commonproto.AgentMessage, *Resp], *commonproto.AgentMessage) (*commonproto.UsageAck, bool)
}

type ServerMessageParts[ManifestResp any] struct {
	RequestID            util.UUID
	Type                 string
	ApplyAgentSettings   *commonproto.ApplyAgentSettings
	AuthRefresh          *commonproto.AuthRefresh
	UsageAck             *commonproto.UsageAck
	AuthManifestResponse ManifestResp
}

type AgentServerMessages[Resp any, ManifestResp any] interface {
	BuildServerMessage(ServerMessageParts[ManifestResp]) *Resp
	BuildInvalidAuthManifestResponse(nodeID util.UUID, message string) ManifestResp
}

type AgentServer[Resp any, ManifestResp any] struct {
	NodeStatus        func(util.UUID) (string, error)
	streams           *StreamHub[*commonproto.AgentMessage, *Resp]
	manifest          AgentServerHandler[ManifestResp]
	messages          AgentServerMessages[Resp, ManifestResp]
	telemetry         AgentServerTelemetry[Resp]
	expectedAgentType string
	lookup            InstallationLookup
	results           queue.Store
}

func NewAgentServer[Resp any, ManifestResp any](manifest AgentServerHandler[ManifestResp], messages AgentServerMessages[Resp, ManifestResp], telemetry AgentServerTelemetry[Resp], expectedAgentType string, lookup InstallationLookup, stores ...queue.Store) *AgentServer[Resp, ManifestResp] {
	return &AgentServer[Resp, ManifestResp]{
		streams:           NewStreamHub[*commonproto.AgentMessage, *Resp](),
		manifest:          manifest,
		messages:          messages,
		telemetry:         telemetry,
		expectedAgentType: expectedAgentType,
		lookup:            lookup,
		results:           SelectTransportStore(stores),
	}
}

func (s *AgentServer[Resp, ManifestResp]) Connect(stream grpc.BidiStreamingServer[commonproto.AgentMessage, Resp]) error {
	return s.streams.Connect(stream, s)
}

func (s *AgentServer[Resp, ManifestResp]) Request(ctx context.Context, nodeID util.UUID, requestID util.UUID, msg *Resp) (*commonproto.AgentMessage, error) {
	if s.NodeStatus != nil {
		mode, err := s.NodeStatus(nodeID)
		if err != nil {
			return nil, err
		}
		if mode == protocol.NodeMaintenance {
			return nil, errors.New(protocol.ServerInMaintenance)
		}
		if mode == protocol.NodeResuming && !IsResumeContext(ctx) {
			return nil, errors.New("SERVER_RESUMING")
		}
	}
	return s.streams.Request(ctx, nodeID, requestID, msg)
}

func (s *AgentServer[Resp, ManifestResp]) RefreshAuth(ctx context.Context, nodeID util.UUID, userID util.UUID) (*commonproto.AuthRefreshResult, error) {
	requestID := util.New()
	refresh := &commonproto.AuthRefresh{
		NodeId: protocol.ToProtoUUID(nodeID),
		UserId: protocol.ToProtoUUID(userID),
	}
	res, err := s.Request(ctx, nodeID, requestID, s.messages.BuildServerMessage(ServerMessageParts[ManifestResp]{
		RequestID:   requestID,
		Type:        "auth_refresh",
		AuthRefresh: refresh,
	}))
	if errors.Is(err, ErrAgentNodeNotConnected) {
		return nil, fmt.Errorf("agent node %s is not connected", nodeID)
	}
	if err != nil {
		return nil, err
	}
	result := res.GetAuthRefreshResult()
	if result == nil {
		return nil, errors.New("missing auth refresh result")
	}
	if result.GetStatus() == "ok" || result.GetStatus() == "applied" {
		if protocol.UUIDValue(result.GetNodeId()) != nodeID || protocol.UUIDValue(result.GetUserId()) != userID || result.GetAppliedSnapshotVersionMs() < 0 {
			return nil, errors.New("auth refresh acknowledgement does not match requested identity or version")
		}
		return result, nil
	}
	if result.GetError() != "" {
		return result, errors.New(diagnostics.Text(result.GetError()))
	}
	return result, fmt.Errorf("auth refresh status %s", result.GetStatus())
}

func (s *AgentServer[Resp, ManifestResp]) RefreshAuthApplied(ctx context.Context, nodeID util.UUID, userID util.UUID) (int64, error) {
	result, err := s.RefreshAuth(ctx, nodeID, userID)
	if err != nil {
		return 0, err
	}
	return result.GetAppliedSnapshotVersionMs(), nil
}

func (s *AgentServer[Resp, ManifestResp]) HandleIncoming(ctx context.Context, node *StreamNode[*commonproto.AgentMessage, *Resp], msg *commonproto.AgentMessage) {
	s.streams.HandleIncoming(ctx, s, node, msg)
}

func (s *AgentServer[Resp, ManifestResp]) Register(nodeID util.UUID, node *StreamNode[*commonproto.AgentMessage, *Resp]) {
	s.streams.Register(nodeID, node)
}

func (s *AgentServer[Resp, ManifestResp]) Unregister(nodeID util.UUID, node *StreamNode[*commonproto.AgentMessage, *Resp]) {
	s.streams.Unregister(nodeID, node)
}

func (s *AgentServer[Resp, ManifestResp]) Get(nodeID util.UUID) *StreamNode[*commonproto.AgentMessage, *Resp] {
	return s.streams.Get(nodeID)
}

func (s *AgentServer[Resp, ManifestResp]) ParseHello(msg *commonproto.AgentMessage) (HelloIdentity, bool) {
	if protocol.ValidateUUIDs(msg) != nil {
		return HelloIdentity{}, false
	}
	if msg.GetType() != "hello" {
		return HelloIdentity{}, false
	}
	hello := msg.GetHello()
	return HelloIdentity{
		NodeID:         protocol.UUIDValue(hello.GetNodeId()),
		InstallationID: protocol.UUIDValue(hello.GetInstallationId()),
		AgentType:      hello.GetAgentType(),
	}, true
}

func (s *AgentServer[Resp, ManifestResp]) AuthenticateInstallation(ctx context.Context, hello HelloIdentity) (InstallationIdentity, error) {
	identity, err := AuthenticateMTLSInstallation(ctx, hello, s.expectedAgentType, s.lookup)
	if err != nil {
		return identity, err
	}
	mode := protocol.NodeActive
	if s.NodeStatus != nil {
		mode, err = s.NodeStatus(identity.NodeID)
	}
	if err != nil {
		return identity, err
	}
	if !protocol.ValidNodeLifecycle(mode) {
		return identity, errors.New("server is not available")
	}
	identity.Lifecycle = mode
	return identity, grpc.SendHeader(ctx, metadata.Pairs(protocol.LifecycleHeader, mode))
}

func (s *AgentServer[Resp, ManifestResp]) StreamReady(id util.UUID, mode string) error {
	if s.NodeStatus == nil {
		return nil
	}
	current, err := s.NodeStatus(id)
	if err != nil {
		return err
	}
	if current != mode {
		return errors.New("node lifecycle changed during handshake")
	}
	return nil
}

func (s *AgentServer[Resp, ManifestResp]) RequestID(msg *commonproto.AgentMessage) util.UUID {
	return protocol.UUIDValue(msg.GetRequestId())
}

func (s *AgentServer[Resp, ManifestResp]) HandleMessage(ctx context.Context, node *StreamNode[*commonproto.AgentMessage, *Resp], msg *commonproto.AgentMessage) {
	if protocol.ValidateUUIDs(msg) != nil {
		return
	}
	switch msg.GetType() {
	case "auth_manifest_request":
		if s.NodeStatus != nil {
			mode, err := s.NodeStatus(node.NodeID())
			if err != nil || mode == protocol.NodeMaintenance {
				node.Send(s.messages.BuildServerMessage(ServerMessageParts[ManifestResp]{RequestID: protocol.UUIDValue(msg.GetRequestId()), Type: "auth_manifest_response", AuthManifestResponse: s.messages.BuildInvalidAuthManifestResponse(node.NodeID(), protocol.ServerInMaintenance)}))
				return
			}
		}
		id := protocol.UUIDValue(msg.GetRequestId())
		if id.IsZero() {
			return
		}
		saved, claimed, err := queue.AcquireProcessing(ctx, s.results, node.InstallationID(), id, msg.GetType())
		if err != nil {
			slog.Warn("cannot claim manifest request", "error", err)
			return
		}
		if !claimed {
			response, ok := any(new(Resp)).(proto.Message)
			if ok && proto.Unmarshal(saved.Result, response) == nil {
				node.Send(any(response).(*Resp))
			}
			return
		}
		defer queue.ReleaseIncomplete(s.results, node.InstallationID(), id)
		response, ok := s.buildAuthManifestResponse(ctx, node, msg)
		if !ok {
			return
		}
		wire, ok := any(response).(proto.Message)
		if !ok {
			return
		}
		raw, err := proto.Marshal(wire)
		if err == nil {
			err = s.results.CompleteProcessing(ctx, node.InstallationID(), id, msg.GetType(), queue.StatusSucceeded, raw, "")
		}
		if err != nil {
			slog.Warn("cannot complete manifest request", "error", err)
			return
		}
		node.Send(response)
	case "heartbeat":
		if heartbeat := msg.GetHeartbeat(); heartbeat != nil && s.telemetry != nil {
			s.telemetry.HandleHeartbeat(ctx, node, heartbeat)
		}
	case "online":
		if report := msg.GetOnlineReport(); report != nil && s.telemetry != nil {
			s.telemetry.HandleOnline(ctx, node, report)
		}
	case "usage_batch", "vpn_state":
		if s.telemetry != nil {
			ack, handled := s.telemetry.HandleUsageBatch(ctx, node, msg)
			if handled {
				node.Send(s.messages.BuildServerMessage(ServerMessageParts[ManifestResp]{
					RequestID: protocol.UUIDValue(msg.GetRequestId()),
					Type:      "usage_ack",
					UsageAck:  ack,
				}))
			}
		}
	}
}

func (s *AgentServer[Resp, ManifestResp]) buildAuthManifestResponse(ctx context.Context, node *StreamNode[*commonproto.AgentMessage, *Resp], msg *commonproto.AgentMessage) (*Resp, bool) {
	request := msg.GetAuthManifestRequest()
	if request == nil || protocol.UUIDValue(request.GetNodeId()) != node.NodeID() {
		return s.messages.BuildServerMessage(ServerMessageParts[ManifestResp]{
			RequestID:            protocol.UUIDValue(msg.GetRequestId()),
			Type:                 "auth_manifest_response",
			AuthManifestResponse: s.messages.BuildInvalidAuthManifestResponse(node.NodeID(), "invalid auth manifest request"),
		}), true
	}
	return s.messages.BuildServerMessage(ServerMessageParts[ManifestResp]{
		RequestID:            protocol.UUIDValue(msg.GetRequestId()),
		Type:                 "auth_manifest_response",
		AuthManifestResponse: s.manifest.BuildAuthManifestResponse(ctx, request),
	}), true
}
