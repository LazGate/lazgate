package connections

import (
	"context"
	"errors"
	"testing"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

type workflowStore struct {
	Store
	user  model.User
	saved int
	err   error
}

func (s *workflowStore) GetUser(util.UUID) (model.User, error) { return s.user, nil }
func (s *workflowStore) CreateConnectionBundle(b model.ConnectionBundle) (model.ConnectionBundle, error) {
	s.saved++
	return b, s.err
}

type workflowQueue struct {
	queue.NopStore
	sent int
}

func (q *workflowQueue) EnqueueIfAbsent(context.Context, queue.Message) error {
	q.sent++
	return nil
}

func TestPreparationAndPersistenceBoundaries(t *testing.T) {
	failure := errors.New("preparation failed")
	for _, stage := range []string{"success", "prepare", "persist", "unsupported"} {
		t.Run(stage, func(t *testing.T) {
			st := &workflowStore{user: model.User{ID: util.New(), Status: model.UserStatusActive}}
			q := &workflowQueue{}
			node := model.Node{ID: util.New(), Type: model.NodeTypeNativeHy2}
			called := 0
			adapters := map[model.NodeType]Preparer{}
			if stage != "unsupported" {
				adapters[node.Type] = func(n model.Node, c model.Connection) (model.ConnectionBundle, error) {
					called++
					if n.ID != node.ID || c.NodeID != n.ID || c.UserID != st.user.ID || c.ID.IsZero() {
						t.Fatal("preparer received an invalid connection identity")
					}
					if stage == "prepare" {
						return model.ConnectionBundle{}, failure
					}
					return model.ConnectionBundle{Connection: c}, nil
				}
			}
			if stage == "persist" {
				st.err = failure
			}
			s := New(st, adapters)
			delete(adapters, node.Type)
			s.SetTransport(q)
			_, err := s.CreateConnection(context.Background(), ConnectionInput{UserID: st.user.ID, Node: node, Protocol: model.ProtocolHysteria2, Name: "Phone"})
			wantErr, wantSaved, wantSent, wantCalled := error(nil), 1, 0, 1
			switch stage {
			case "success":
				wantSent = 1
			case "prepare":
				wantErr, wantSaved = failure, 0
			case "persist":
				wantErr = failure
			case "unsupported":
				wantErr, wantSaved, wantCalled = ErrUnsupportedNodeType, 0, 0
			}
			if !errors.Is(err, wantErr) || st.saved != wantSaved || q.sent != wantSent || called != wantCalled {
				t.Fatalf("err=%v saved=%d sent=%d prepared=%d", err, st.saved, q.sent, called)
			}
		})
	}
}
