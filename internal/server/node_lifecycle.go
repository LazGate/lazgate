package server

import (
	"context"
	"errors"
	cp "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/protocol"
	"time"

	"laz/internal/common/util"
	agentcascade "laz/internal/server/agent/cascade"
	agentcommon "laz/internal/server/agent/common"
	domain "laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	agentshoes "laz/internal/server/agent/shoes"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
)

func (s *Server) configureLifecycle(settings operations.SettingsUpdateHandler, cancel func(context.Context, util.UUID) error) {
	status := func(id util.UUID) (string, error) { n, e := s.store.GetNode(id); return string(n.Status), e }
	s.shoesAgent.NodeStatus = status
	s.hysteriaAgent.NodeStatus, s.amneziaAgent.NodeStatus, s.masqueAgent.NodeStatus = status, status, status
	disconnect := func(id util.UUID) {
		if n := s.shoesAgent.Get(id); n != nil {
			n.Close()
		}
		if n := s.hysteriaAgent.Get(id); n != nil {
			n.Close()
		}
		if n := s.amneziaAgent.Get(id); n != nil {
			n.Close()
		}
		if n := s.masqueAgent.Get(id); n != nil {
			n.Close()
		}
	}
	requesters := map[model.NodeType]agentcommon.RuntimeRequester{model.NodeTypeNativeHy2: s.hysteriaAgent, model.NodeTypeNativeAmneziaWG: s.amneziaAgent, model.NodeTypeNativeShoes: s.shoesAgent, model.NodeTypeNativeMasque: s.masqueAgent}
	cascades := &agentcascade.Service{ApplyShoes: (agentshoes.SettingsOperation{Store: s.store, Hub: s.shoesAgent}).ApplyCascade, Store: s.store, Connections: s.connections, DownloadBase: s.agentDownloadBase}
	s.lifecycle = &operations.Lifecycle{Store: s.store, Journal: s.operations, Settings: settings, Disconnect: disconnect, CancelPending: cancel,
		Cascade:        cascades.Reapply,
		PrepareCascade: cascades.PrepareResume,
		RelatedNodes: func(ctx context.Context, id util.UUID) ([]util.UUID, error) {
			state, e := s.store.(domain.Store).CascadeState(ctx)
			if e != nil {
				return nil, e
			}
			ids := state.RelatedNodes(id)
			var host util.UUID
			for _, n := range state.Nodes {
				if n.ID == id {
					host = n.HostID
				}
			}
			if !host.IsZero() {
				for _, n := range state.Nodes {
					if n.HostID == host {
						ids = append(ids, n.ID)
					}
				}
			}
			return ids, nil
		},
		Load:          s.loadResumeSettings,
		AgentSettings: s.resumeAgentSettings,
		SSHContext: func(ctx context.Context, id util.UUID, host string) (context.Context, error) {
			instance, err := s.store.GetActiveNodeInstance(id)
			if err != nil {
				return ctx, err
			}
			return provisioning.WithTemporarySSHAddress(ctx, instance.Host, instance.SSHPort, host)
		},
		Inspect: func(ctx context.Context, n model.Node) error {
			_, e := agentcommon.InspectNetwork(ctx, requesters[n.Type], n.ID, false)
			return e
		},
		Sync: func(ctx context.Context, n model.Node) error {
			users := map[util.UUID]bool{}
			var required int64
			for _, c := range s.store.ListConnections() {
				if c.NodeID == n.ID {
					users[c.UserID] = true
					required = max(required, c.DesiredVersionMS)
				}
			}
			user := util.New()
			for id := range users {
				user = id
				break
			}
			var cursor int64
			var err error
			switch n.Type {
			case model.NodeTypeNativeHy2:
				cursor, err = s.hysteriaAgent.RefreshAuthApplied(ctx, n.ID, user)
			case model.NodeTypeNativeAmneziaWG:
				cursor, err = s.amneziaAgent.RefreshAuthApplied(ctx, n.ID, user)
			case model.NodeTypeNativeShoes:
				cursor, err = s.shoesAgent.RefreshAuthApplied(ctx, n.ID, user)
			case model.NodeTypeNativeMasque:
				cursor, err = s.masqueAgent.RefreshAuthApplied(ctx, n.ID, user)
			}
			if err != nil {
				return err
			}
			if cursor < required {
				return errors.New("Синхронизация подключений ещё не завершена")
			}
			for id := range users {
				if _, err = s.store.FinalizeConnectionsForAuthSnapshot(n.ID, id, cursor); err != nil {
					return err
				}
			}
			return nil
		},
	}
	for _, step := range operations.ResumeSteps {
		s.worker.Register(step, s.lifecycle)
	}
	previous := s.worker.Reconcile
	s.worker.Reconcile = func(ctx context.Context) error {
		if err := s.lifecycle.Reconcile(ctx); err != nil {
			return err
		}
		return previous(ctx)
	}
	s.worker.Guard = s.lifecycle.Guard
}

func (s *Server) resumeAgentSettings(ctx context.Context, id util.UUID, n model.Node) error {
	settings, err := s.store.GetAgentSettings()
	if err != nil {
		return err
	}
	instance, err := s.store.GetActiveNodeInstance(n.ID)
	if err != nil {
		return err
	}
	var installation util.UUID
	for _, v := range s.store.ListAgentInstallations() {
		if v.NodeInstanceID == instance.ID && v.Status == model.StatusActive {
			installation = v.ID
			break
		}
	}
	if installation.IsZero() {
		return errors.New("active installation not found")
	}
	requesters := map[model.NodeType]agentcommon.AgentSettingsRequester{model.NodeTypeNativeHy2: s.hysteriaAgent, model.NodeTypeNativeAmneziaWG: s.amneziaAgent, model.NodeTypeNativeShoes: s.shoesAgent, model.NodeTypeNativeMasque: s.masqueAgent}
	response, err := requesters[n.Type].RequestAgentSettings(ctx, n.ID, id, &cp.ApplyAgentSettings{InstallationId: protocol.ToProtoUUID(installation), Settings: settings, ExpiresAtMs: time.Now().Add(time.Minute).UnixMilli()})
	if err != nil {
		return err
	}
	ack := response.GetAgentSettingsResult()
	if ack.GetStatus() != "applied" || ack.GetAppliedRevision() != settings.Revision {
		return errors.New("server settings were not acknowledged")
	}
	if err = s.store.MarkAgentSettingsApplied(installation, settings); err != nil {
		return err
	}
	return s.store.MarkAgentSettingsScheduled(installation, settings.Revision)
}

func (s *Server) loadResumeSettings(ctx context.Context, id util.UUID) (operations.SettingsUpdate, error) {
	p := operations.SettingsUpdate{NodeID: id, Resuming: true}
	n, err := s.store.GetNode(id)
	if err != nil {
		return p, err
	}
	var endpoint string
	switch n.Type {
	case model.NodeTypeNativeShoes:
		c, e := s.store.GetHysteria2NodeConfig(id)
		if e != nil {
			return p, e
		}
		previous := c
		c.ConfigVersionMS = max(time.Now().UnixMilli(), c.ConfigVersionMS+1)
		p.Shoes, p.PreviousShoes = &c, &previous
		endpoint = c.EndpointHost
	case model.NodeTypeNativeHy2:
		c, e := s.store.GetHysteria2NodeConfig(id)
		if e != nil {
			return p, e
		}
		previous := c
		c.ConfigVersionMS = max(time.Now().UnixMilli(), c.ConfigVersionMS+1)
		p.Hysteria, p.PreviousHysteria = &c, &previous
		endpoint = c.EndpointHost
	case model.NodeTypeNativeAmneziaWG:
		c, e := s.store.GetAmneziaWGNodeConfig(id)
		if e != nil {
			return p, e
		}
		previous := c
		c.ConfigVersionMS = max(time.Now().UnixMilli(), c.ConfigVersionMS+1)
		p.Amnezia, p.PreviousAmnezia = &c, &previous
		endpoint = c.EndpointHost
	case model.NodeTypeNativeMasque:
		c, e := s.store.GetMasqueNodeConfig(id)
		if e != nil {
			return p, e
		}
		previous := c
		c.ConfigVersionMS = max(time.Now().UnixMilli(), c.ConfigVersionMS+1)
		p.Masque, p.PreviousMasque = &c, &previous
		endpoint = c.EndpointHost
	default:
		return p, errors.New("unsupported VPN protocol")
	}
	p.Network, err = s.store.GetNodeNetworkSettings(ctx, id)
	if err != nil {
		return p, err
	}
	p.PreviousDDNS, err = ddns.New(s.store).Current(ctx, id, endpoint)
	return p, err
}
