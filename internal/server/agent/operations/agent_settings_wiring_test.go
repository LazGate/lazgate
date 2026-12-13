package operations_test

import (
	"context"
	"encoding/json"
	cp "laz/generated/nodeproto/agentcommon"
	am "laz/generated/nodeproto/amnezia"
	hy "laz/generated/nodeproto/hysteria"
	ma "laz/generated/nodeproto/masque"
	"laz/internal/common/protocol"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	amnezia "laz/internal/server/agent/amnezia"
	common "laz/internal/server/agent/common"
	hysteria "laz/internal/server/agent/hysteria"
	masque "laz/internal/server/agent/masque"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
	"testing"
	"time"
)

type settingsACKStore struct{ applied uint64 }

func (s *settingsACKStore) PendingAgentSettings() ([]model.PendingAgentSettings, error) {
	return nil, nil
}
func (s *settingsACKStore) MarkAgentSettingsScheduled(util.UUID, uint64) error { return nil }
func (s *settingsACKStore) MarkAgentSettingsApplied(_ util.UUID, v *cp.AgentSettings) error {
	s.applied = v.Revision
	return nil
}
func testSettingsWiring[R any, M any](t *testing.T, server *common.AgentServer[R, M], typ model.NodeType, read func(*R) *cp.ApplyAgentSettings) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	nodeID, installationID, requestID := util.New(), util.New(), util.New()
	node := common.NewStreamNode[*cp.AgentMessage, *R](nodeID, installationID, func() {}, 2, 2)
	server.Register(nodeID, node)
	defer server.Unregister(nodeID, node)
	st := &settingsACKStore{}
	h := operations.AgentSettingsHandler{Store: st, Requesters: map[model.NodeType]common.AgentSettingsRequester{typ: server}}
	settings := protocol.DefaultAgentSettings()
	settings.Revision = 42
	raw, _ := json.Marshal(model.PendingAgentSettings{NodeID: nodeID, InstallationID: installationID, NodeType: typ, Settings: settings})
	msg := queue.Message{ID: requestID, Type: operations.ApplyAgentSettings, Payload: raw, ExpirationBase: time.Now()}
	msg.Deadline = operations.ExpirationPolicy().Deadline(msg)
	done := make(chan error, 1)
	go func() {
		result, err := h.Handle(ctx, msg)
		if err == nil && result.Status != queue.StatusApplied {
			err = context.Canceled
		}
		done <- err
	}()
	select {
	case envelope := <-node.Outgoing():
		command := read(envelope)
		if command.GetSettings().GetRevision() != 42 || command.GetExpiresAtMs() != msg.Deadline.UnixMilli() || protocol.UUIDValue(command.GetInstallationId()) != installationID {
			t.Fatal(command)
		}
		if st.applied != 0 {
			t.Fatal("desired revision counted as applied before ACK")
		}
		server.HandleIncoming(ctx, node, &cp.AgentMessage{Type: "agent_settings_result", RequestId: protocol.ToProtoUUID(requestID), AgentSettingsResult: &cp.AgentSettingsResult{Status: "applied", AppliedRevision: 42}})
	case <-ctx.Done():
		t.Fatal("command missing")
	}
	if err := <-done; err != nil || st.applied != 42 {
		t.Fatal("ack not persisted", err, st.applied)
	}
}
func TestAgentSettingsRealProtocolHubs(t *testing.T) {
	t.Run("masque", func(t *testing.T) {
		h := masque.NewHub(nil, queue.NopStore{})
		testSettingsWiring(t, h.AgentServer, model.NodeTypeNativeMasque, func(v *ma.ServerMessage) *cp.ApplyAgentSettings { return v.ApplyAgentSettings })
	})
	t.Run("hysteria", func(t *testing.T) {
		h := hysteria.NewHub(nil, "hysteria2")
		testSettingsWiring(t, h.AgentServer, model.NodeTypeNativeHy2, func(v *hy.ServerMessage) *cp.ApplyAgentSettings { return v.ApplyAgentSettings })
	})
	t.Run("amnezia", func(t *testing.T) {
		h := amnezia.NewHub(nil, "amneziawg")
		testSettingsWiring(t, h.AgentServer, model.NodeTypeNativeAmneziaWG, func(v *am.ServerMessage) *cp.ApplyAgentSettings { return v.ApplyAgentSettings })
	})
}
