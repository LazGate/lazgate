package common

import (
	"context"
	"testing"

	commonproto "laz/generated/nodeproto/agentcommon"
	hysteriaproto "laz/generated/nodeproto/hysteria"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
)

type malformedServerStream struct{ message *hysteriaproto.ServerMessage }

func (s malformedServerStream) Send(*commonproto.AgentMessage) error        { return nil }
func (s malformedServerStream) Recv() (*hysteriaproto.ServerMessage, error) { return s.message, nil }

func TestMalformedUUIDRejectedBeforePendingResolution(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	id := util.New()
	response := make(chan *hysteriaproto.ServerMessage, 1)
	session := &grpcSession[*hysteriaproto.ServerMessage]{ctx: ctx, cancel: cancel, pending: map[util.UUID]chan *hysteriaproto.ServerMessage{id: response}}
	stream := malformedServerStream{message: &hysteriaproto.ServerMessage{
		RequestId:   protocol.ToProtoUUID(id),
		AuthRefresh: &commonproto.AuthRefresh{NodeId: protocol.ToProtoUUID(util.New()), UserId: &commonproto.UUID{Value: make([]byte, 15)}},
	}}
	client := NewGRPCClient[*hysteriaproto.EditServerConfig, *hysteriaproto.ServerMessage](GRPCClientConfig{}, nil)
	incoming := make(chan *hysteriaproto.ServerMessage, 1)
	if err := client.receiveLoop(ctx, session, stream, incoming); err == nil {
		t.Fatal("malformed UUID was accepted")
	}
	if len(response) != 0 || len(incoming) != 0 {
		t.Fatal("malformed message reached pending response or dispatch queue")
	}
}

func TestMalformedUUIDRejectedBeforeRuntimeDispatch(t *testing.T) {
	client := NewGRPCClient[*testServerConfig, *testServerMessage](GRPCClientConfig{}, nil)
	delegate := &testDelegate{}
	client.HandleIncoming(context.Background(), delegate, &testServerMessage{
		typ: "runtime_command", requestID: util.New(),
		runtime: &commonproto.RuntimeCommand{Id: &commonproto.UUID{Value: make([]byte, 17)}},
	})
	if delegate.runtimeExecutions != 0 {
		t.Fatal("malformed UUID reached runtime execution")
	}
}
