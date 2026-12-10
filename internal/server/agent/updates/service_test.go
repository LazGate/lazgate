package updates

import (
	"context"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"strings"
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

type partiallyUnreadableNodes struct {
	readinessStore
	missing util.UUID
}

func (s partiallyUnreadableNodes) GetActiveNodeInstance(node util.UUID) (model.NodeInstance, error) {
	if node == s.missing {
		return model.NodeInstance{}, errors.New("registration read failed")
	}
	return s.readinessStore.GetActiveNodeInstance(node)
}
func TestReadyRequiresEveryReviewedNodeRegistration(t *testing.T) {
	owner, missing := util.New(), util.New()
	svc := Service{Store: partiallyUnreadableNodes{readinessStore{installation: owner}, missing}, ConfirmHysteria: func(context.Context, util.UUID, util.UUID) error { return nil }}
	plan := Plan{ID: util.New(), NodeIDs: []util.UUID{util.New(), missing}, Components: []PlannedComponent{{Installed: Installed{Component: Hysteria, InstallationID: owner}, Target: ComponentRelease{Version: "1.10.0"}}}}
	if err := svc.Ready(t.Context(), plan, time.Now().Add(-time.Minute)); err == nil || !strings.Contains(err.Error(), missing.String()) {
		t.Fatal(err)
	}
}

func TestReadyRejectsReassignedReviewedNode(t *testing.T) {
	owner, node := util.New(), util.New()
	svc := Service{Store: readinessStore{installation: owner}, ConfirmHysteria: func(context.Context, util.UUID, util.UUID) error { return nil }}
	plan := Plan{ID: util.New(), NodeIDs: []util.UUID{node}, NodeInstallations: map[util.UUID]util.UUID{node: util.New()}, Components: []PlannedComponent{{Installed: Installed{Component: Hysteria, InstallationID: owner}, Target: ComponentRelease{Version: "1.10.0"}}}}
	if err := svc.Ready(t.Context(), plan, time.Now().Add(-time.Minute)); err == nil || !strings.Contains(err.Error(), node.String()) {
		t.Fatal(err)
	}
}
