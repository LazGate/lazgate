package cascade

import (
	"context"
	"encoding/json"
	"fmt"

	"gopkg.in/yaml.v3"
	hyconfig "laz/internal/common/protocol/hysteria/config"
	"laz/internal/common/util"
	domain "laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
)

// Remove obsolete dependencies before applying ordinary VPN settings; reconcile
// again after credential synchronization to update incoming links as well.
func (s *Service) PrepareResume(ctx context.Context, node model.Node) error {
	return s.reconcile(ctx, node, false)
}
func (s *Service) Reapply(ctx context.Context, node model.Node) error {
	return s.reconcile(ctx, node, true)
}

func (s *Service) reconcile(ctx context.Context, node model.Node, incoming bool) error {
	st, err := s.stateStore()
	if err != nil {
		return err
	}
	if err = s.discoverAvailable(ctx, node.ID); err != nil {
		return err
	}
	state, err := st.CascadeState(ctx)
	if err != nil {
		return err
	}
	var host util.UUID
	for _, n := range state.Nodes {
		if n.ID == node.ID {
			host = n.HostID
		}
	}
	// An exit selected while offline may not have a verified host identity yet.
	for _, link := range state.Links {
		if link.HostID == host || incoming && link.ExitNodeID == node.ID {
			if err = s.discoverAvailable(ctx, link.ExitNodeID); err != nil {
				return err
			}
		}
	}
	state, err = st.CascadeState(ctx)
	if err != nil {
		return err
	}
	for _, link := range state.Links {
		if link.HostID != host && (!incoming || link.ExitNodeID != node.ID) {
			continue
		}
		for _, m := range state.Memberships {
			if m.LinkID == link.ID {
				if _, err = state.Attach(m.NodeID, link.ExitNodeID, m.Policy, Countries()); err != nil {
					return err
				}
			}
		}
	}
	ownApplied := false
	for _, link := range state.Links {
		own := link.HostID == host
		if !own && (!incoming || link.ExitNodeID != node.ID) {
			continue
		}
		var selected domain.Membership
		var source model.Node
		v := snapshot{State: state, PreviousLink: &link}
		for _, m := range state.Memberships {
			if m.LinkID != link.ID {
				continue
			}
			n, e := s.Store.GetNode(m.NodeID)
			if e != nil {
				return e
			}
			v.Sources = append(v.Sources, m.NodeID)
			if n.Status == model.StatusMaintenance || n.Status == model.StatusDeleted {
				continue
			}
			if source.ID.IsZero() || n.ID == node.ID {
				selected, source = m, n
			}
		}
		if source.ID.IsZero() {
			continue
		}
		v.Hysteria = source.Type == model.NodeTypeNativeShoes || source.Type == model.NodeTypeNativeHy2
		if own && (v.Hysteria && source.Type != node.Type || !v.Hysteria && (node.Type == model.NodeTypeNativeHy2 || node.Type == model.NodeTypeNativeShoes)) {
			continue
		}
		raw, e := json.Marshal(v)
		if e != nil {
			return e
		}
		exit, e := s.Store.GetNode(link.ExitNodeID)
		if e != nil {
			return e
		}
		p := operations.CascadeUpdate{Shoes: source.Type == model.NodeTypeNativeShoes, OperationID: util.New(), NodeID: source.ID, Reapply: true, UpdateTunnel: true, UpdateRouting: true, Plan: domain.Plan{Link: link, Membership: selected}, Snapshot: raw, ExitMaintenance: exit.Status == model.StatusMaintenance}
		if own {
			p.ExecutionNodeID = node.ID
			ownApplied = true
		}
		if e = s.Apply(ctx, p); e != nil {
			return fmt.Errorf("%s: %w", source.Name, e)
		}
		if e = s.Verify(ctx, p); e != nil {
			return fmt.Errorf("%s → %s: %w", source.Name, exit.Name, e)
		}
		if e = s.VerifyRouting(ctx, p); e != nil {
			return fmt.Errorf("%s: %w", source.Name, e)
		}
	}
	if !ownApplied {
		return s.clearOwnRouting(ctx, node)
	}
	return nil
}

func (s *Service) clearOwnRouting(ctx context.Context, node model.Node) error {
	if node.Type == model.NodeTypeNativeShoes {
		return nil
	}
	if node.Type == model.NodeTypeNativeHy2 {
		base, err := s.run(ctx, node.ID, "set -eu\ncat /etc/hysteria/config.yaml\n")
		if err != nil {
			return err
		}
		var current map[string]any
		if err = yaml.Unmarshal([]byte(base), &current); err != nil {
			return err
		}
		if err = hyconfig.StripCascade(current); err != nil {
			return err
		}
		raw, err := yaml.Marshal(current)
		if err != nil {
			return err
		}
		_, err = s.run(ctx, node.ID, "set -eu\n"+writeFile("/etc/hysteria/config.yaml", string(raw))+`hy_user=$(systemctl show hysteria-server -p User --value)
chown "${hy_user:-root}" /etc/hysteria/config.yaml
rm -f /etc/hysteria/lazgate-cascade-client.yaml /etc/systemd/system/hysteria-server.service.d/60-lazgate-cascade.conf
systemctl daemon-reload
systemctl restart hysteria-server
systemctl is-active --quiet hysteria-server
`)
		return err
	}
	_, err := s.run(ctx, node.ID, "set -eu\n"+existingCascadeLock+`if test -f /etc/lazgate-cascade/conf.json || test -f /etc/amnezia/amneziawg/lz-awg-out.conf || test -L /etc/lazgate-cascade/awg0.conf || test -L /etc/lazgate-cascade/masque0.conf; then
rm -f /etc/systemd/system/awg-quick@awg0.service.d/60-lazgate-cascade.conf /etc/systemd/system/laz-masque.service.d/60-lazgate-cascade.conf
systemctl daemon-reload
`+linuxTeardown+`systemctl disable --now awg-quick@lz-awg-out.service 2>/dev/null || true
rm -f /etc/lazgate-cascade/conf.json /etc/lazgate-cascade/awg0.conf /etc/lazgate-cascade/masque0.conf /etc/amnezia/amneziawg/lz-awg-out.conf
fi
`)
	return err
}
