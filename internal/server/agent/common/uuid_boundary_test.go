package common

import (
	"context"
	"testing"
	"time"

	commonproto "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
)

type boundaryRouter struct{ dispatched int }

func (*boundaryRouter) ParseHello(*commonproto.AgentMessage) (HelloIdentity, bool) {
	return HelloIdentity{}, false
}
func (*boundaryRouter) AuthenticateInstallation(context.Context, HelloIdentity) (InstallationIdentity, error) {
	panic("unexpected authentication")
}
func (*boundaryRouter) RequestID(msg *commonproto.AgentMessage) util.UUID {
	return protocol.UUIDValue(msg.GetRequestId())
}
func (r *boundaryRouter) HandleMessage(context.Context, *StreamNode[*commonproto.AgentMessage, int], *commonproto.AgentMessage) {
	r.dispatched++
}

func TestServerRejectsMalformedUUIDBeforePendingAndDispatch(t *testing.T) {
	id := util.New()
	node := NewStreamNode[*commonproto.AgentMessage, int](util.New(), util.New(), nil, 1, 1)
	pending := make(chan *commonproto.AgentMessage, 1)
	node.pending[id] = pending
	router := &boundaryRouter{}
	hub := NewStreamHub[*commonproto.AgentMessage, int]()
	for _, requestID := range []util.UUID{id, util.New()} {
		hub.HandleIncoming(context.Background(), router, node, &commonproto.AgentMessage{
			RequestId:  protocol.ToProtoUUID(requestID),
			UsageBatch: &commonproto.UsageBatch{NodeId: protocol.ToProtoUUID(util.New()), Records: []*commonproto.UsageRecord{{ConnectionId: &commonproto.UUID{Value: make([]byte, 15)}}}},
		})
	}
	if len(pending) != 0 || router.dispatched != 0 {
		t.Fatal("malformed UUID reached pending response or dispatch")
	}
}

func TestDuplicatePendingResponseDoesNotBlockDispatch(t *testing.T) {
	id := util.New()
	node := NewStreamNode[*commonproto.AgentMessage, int](util.New(), util.New(), nil, 1, 1)
	pending := make(chan *commonproto.AgentMessage, 1)
	node.pending[id] = pending
	router := &boundaryRouter{}
	hub := NewStreamHub[*commonproto.AgentMessage, int]()
	first := &commonproto.AgentMessage{RequestId: protocol.ToProtoUUID(id)}
	hub.HandleIncoming(context.Background(), router, node, first)
	done := make(chan struct{})
	go func() {
		hub.HandleIncoming(context.Background(), router, node, &commonproto.AgentMessage{RequestId: protocol.ToProtoUUID(id)})
		hub.HandleIncoming(context.Background(), router, node, &commonproto.AgentMessage{})
		close(done)
	}()
	select {
	case <-done:
		if router.dispatched != 1 || <-pending != first {
			t.Fatal("duplicate replaced first response or prevented dispatch")
		}
	case <-time.After(time.Second):
		<-pending // Unblock the pre-fix implementation before failing.
		<-done
		t.Fatal("duplicate agent response blocked message processing")
	}
}

func TestRevokedStreamCannotDispatchOrCompletePendingRequest(t *testing.T) {
	id := util.New()
	node := NewStreamNode[*commonproto.AgentMessage, int](util.New(), util.New(), nil, 1, 1)
	node.MarkClosed()
	node.pending[id] = make(chan *commonproto.AgentMessage, 1)
	router := &boundaryRouter{}
	hub := NewStreamHub[*commonproto.AgentMessage, int]()
	for _, req := range []util.UUID{id, {}} {
		hub.HandleIncoming(context.Background(), router, node, &commonproto.AgentMessage{RequestId: protocol.ToProtoUUID(req)})
	}
	if len(node.pending[id]) != 0 || router.dispatched != 0 {
		t.Fatal("revoked stream reached handlers")
	}
	select {
	case <-node.Done():
	default:
		t.Fatal("revoked stream not closed")
	}
}
