package updates

import (
	"context"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"testing"
	"time"
)

type readinessStore struct {
	Store
	installation util.UUID
}

func (s readinessStore) GetNodeRuntime(util.UUID) (model.NodeRuntime, error) {
	return model.NodeRuntime{AgentStatus: "online", AgentVersion: "1.10.0", LastHeartbeatAt: time.Now()}, nil
}
func (s readinessStore) GetActiveNodeInstance(node util.UUID) (model.NodeInstance, error) {
	return model.NodeInstance{ID: node.Derive("instance"), NodeID: node}, nil
}
func (s readinessStore) GetActiveAgentInstallation(util.UUID) (model.AgentInstallation, error) {
	return model.AgentInstallation{ID: s.installation}, nil
}
func TestReadyRequiresLiveConfigurationAcknowledgement(t *testing.T) {
	for _, kind := range []Component{Hysteria, Amnezia} {
		t.Run(string(kind), func(t *testing.T) {
			owner, node, operation := util.New(), util.New(), util.New()
			p := Plan{ID: operation, NodeIDs: []util.UUID{node}, Components: []PlannedComponent{{Installed: Installed{Component: kind, InstallationID: owner}, Target: ComponentRelease{Version: "1.10.0"}}}}
			s := Service{Store: readinessStore{installation: owner}}
			if s.Ready(context.Background(), p, time.Now().Add(-time.Minute)) == nil {
				t.Fatal("heartbeat alone accepted")
			}
			sentinel := errors.New("no fresh ACK")
			confirm := func(_ context.Context, n, o util.UUID) error {
				if n != node || o != operation {
					t.Fatal("confirmation not associated with update")
				}
				return sentinel
			}
			s.ConfirmHysteria = confirm
			s.ConfirmAmnezia = confirm
			if !errors.Is(s.Ready(context.Background(), p, time.Now().Add(-time.Minute)), sentinel) {
				t.Fatal("missing ACK ignored")
			}
			s.ConfirmHysteria = func(context.Context, util.UUID, util.UUID) error { return nil }
			s.ConfirmAmnezia = s.ConfirmHysteria
			if e := s.Ready(context.Background(), p, time.Now().Add(-time.Minute)); e != nil {
				t.Fatal(e)
			}
			p.NodeIDs = nil
			if s.Ready(context.Background(), p, time.Now().Add(-time.Minute)) == nil {
				t.Fatal("missing node bypassed confirmation")
			}
		})
	}
}
