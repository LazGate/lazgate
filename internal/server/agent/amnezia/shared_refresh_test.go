package amnezia

import (
	"context"
	"testing"
	"time"

	commonproto "laz/generated/nodeproto/agentcommon"
	amneziaproto "laz/generated/nodeproto/amnezia"
	"laz/internal/common/protocol"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	agentprotocol "laz/internal/server/agent/common"
	workqueue "laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
)

type refreshStore struct {
	workqueue.AuthStore
	nodeID, userID util.UUID
	versions       []int64
}

func (s *refreshStore) FinalizeConnectionsForAuthSnapshot(nodeID, userID util.UUID, version int64) ([]model.Connection, error) {
	s.nodeID, s.userID = nodeID, userID
	s.versions = append(s.versions, version)
	return nil, nil
}

func (*refreshStore) GetUser(id util.UUID) (model.User, error) {
	return model.User{ID: id}, nil
}

func (*refreshStore) GetNode(id util.UUID) (model.Node, error) {
	return model.Node{ID: id}, nil
}

func TestSharedRefreshHandlerUsesAmneziaStream(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     string
		version    int64
		wrongNode  bool
		wrongUser  bool
		missing    bool
		wantError  bool
		wantStatus queue.Status
	}{
		{name: "applied", status: "applied", version: 42, wantStatus: queue.StatusApplied},
		{name: "ok", status: "ok", version: 42, wantStatus: queue.StatusApplied},
		{name: "stale snapshot retries", status: "applied", version: 41, wantStatus: queue.StatusPending},
		{name: "wrong node", status: "applied", version: 42, wrongNode: true, wantError: true},
		{name: "wrong user", status: "applied", version: 42, wrongUser: true, wantError: true},
		{name: "negative version", status: "applied", version: -1, wantError: true},
		{name: "rejected", status: "failed", wantError: true},
		{name: "missing result", missing: true, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			nodeID, userID := util.New(), util.New()
			hub := NewHub(nil, "amneziawg")
			node := agentprotocol.NewStreamNode[*commonproto.AgentMessage, *amneziaproto.ServerMessage](nodeID, util.New(), cancel, 1, 1)
			hub.Register(nodeID, node)
			defer hub.Unregister(nodeID, node)
			st := &refreshStore{}
			handler := workqueue.AuthRefreshHandler{Store: st, Refresher: hub}
			message := workqueue.NewAuthRefreshMessage(workqueue.AuthRefreshPayload{NodeID: nodeID, UserID: userID, SnapshotVersionMS: 42})
			if message.ActorID != queue.ServerActorID || message.Type != "node.auth.refresh" {
				t.Fatalf("unexpected worker routing: %+v", message)
			}
			type outcome struct {
				result workqueue.Result
				err    error
			}
			done := make(chan outcome, 1)
			go func() {
				requestCtx, cancelRequest := context.WithTimeout(ctx, 500*time.Millisecond)
				defer cancelRequest()
				result, err := handler.Handle(requestCtx, message)
				done <- outcome{result, err}
			}()
			var request *amneziaproto.ServerMessage
			select {
			case request = <-node.Outgoing():
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if request.GetType() != "auth_refresh" || protocol.UUIDValue(request.GetRequestId()).IsZero() || protocol.UUIDValue(request.GetAuthRefresh().GetNodeId()) != nodeID || protocol.UUIDValue(request.GetAuthRefresh().GetUserId()) != userID {
				t.Fatalf("unexpected shared refresh request: %v", request)
			}
			select {
			case result := <-done:
				t.Fatalf("handler completed before acknowledgement: %+v", result)
			default:
			}
			ack := &commonproto.AuthRefreshResult{NodeId: protocol.ToProtoUUID(nodeID), UserId: protocol.ToProtoUUID(userID), Status: tc.status, AppliedSnapshotVersionMs: tc.version}
			if tc.wrongNode {
				ack.NodeId = protocol.ToProtoUUID(util.New())
			}
			if tc.wrongUser {
				ack.UserId = protocol.ToProtoUUID(util.New())
			}
			if tc.missing {
				ack = nil
			}
			hub.HandleIncoming(ctx, node, &commonproto.AgentMessage{Type: "auth_refresh_result", RequestId: request.GetRequestId(), AuthRefreshResult: ack})
			select {
			case got := <-done:
				if (got.err != nil) != tc.wantError {
					t.Fatalf("error = %v, want error %v", got.err, tc.wantError)
				}
				if tc.wantError {
					if len(st.versions) != 0 || got.result.RetryAt.IsZero() {
						t.Fatalf("invalid acknowledgement finalized or did not retry: %+v, %+v", st, got.result)
					}
					return
				}
				if got.result.Status != tc.wantStatus || len(st.versions) != 1 || st.versions[0] != tc.version || st.nodeID != nodeID || st.userID != userID {
					t.Fatalf("unexpected finalization: %+v, %+v", st, got.result)
				}
				if tc.wantStatus == queue.StatusPending && got.result.RetryAt.IsZero() {
					t.Fatal("stale snapshot must retry")
				}
			case <-time.After(6 * time.Second):
				t.Fatal("handler did not finish after request deadline")
			}
		})
	}
}
