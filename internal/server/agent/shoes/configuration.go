package shoes

import (
	"context"
	"errors"
	"net/netip"
	"time"

	pb "laz/generated/nodeproto/shoes"
	"laz/internal/common/firewall"
	"laz/internal/common/managedweb"
	"laz/internal/common/protocol"
	"laz/internal/common/protocol/shoes/config"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
	"laz/internal/server/common/model"
)

type SettingsStore interface {
	GetNode(util.UUID) (model.Node, error)
	GetHysteria2NodeConfig(util.UUID) (model.Hysteria2NodeConfig, error)
	UpdateHysteria2NodeConfig(model.Hysteria2NodeConfig, int64, *provisioning.NetworkSettings) error
}
type SettingsOperation struct {
	Store SettingsStore
	Hub   *Hub
}

func (s SettingsOperation) Matches(p operations.SettingsUpdate) bool { return p.Shoes != nil }
func (s SettingsOperation) PrepareNetwork(p *operations.SettingsUpdate, enabled bool) (string, error) {
	p.Shoes.UseIPv6 = enabled
	return "", nil
}
func (s SettingsOperation) SettingsRecovery(ctx context.Context, p operations.SettingsUpdate, action string) (string, error) {
	return provisioning.RunVPNSettingsRecovery(ctx, s.Store, uninstall.Shoes, p.NodeID, p.RecoveryID(), action)
}
func (s SettingsOperation) PrepareFirewall(ctx context.Context, p operations.SettingsUpdate) (string, error) {
	return provisioning.ApplyRecoverableVPNSettings(ctx, s.Store, uninstall.Shoes, p.NodeID, p.RecoveryID(), false, true, func(ctx context.Context) (string, error) { return "", s.firewall(ctx, p, false) })
}
func publicListeners(c *model.Hysteria2NodeConfig) (map[netip.AddrPort]bool, error) {
	v, err := config.Decode([]byte(c.SettingsJSON))
	if err != nil {
		return nil, err
	}
	out := map[netip.AddrPort]bool{}
	w := v.Web
	if w == nil || w.Mode == "http3" {
		return out, nil
	}
	if w.Mode == "auto" {
		// An unspecified family uses the same host-aware rule as installation.
		out[netip.AddrPortFrom(netip.Addr{}, 443)] = true
		return out, nil
	}
	for _, addr := range []string{w.HTTP, w.HTTPS} {
		if addr == "" {
			continue
		}
		a, err := netip.ParseAddrPort(addr)
		if err != nil {
			return nil, err
		}
		if a.Addr().IsLoopback() || a.Port() == 80 {
			continue
		}
		out[a] = true
	}
	return out, nil
}
func (s SettingsOperation) firewall(ctx context.Context, p operations.SettingsUpdate, rollback bool) error {
	old, next := p.PreviousShoes, p.Shoes
	if rollback {
		old, next = next, old
	}
	if old == nil || next == nil {
		return errors.New("missing Shoes settings")
	}
	before, err := publicListeners(old)
	if err != nil {
		return err
	}
	after, err := publicListeners(next)
	if err != nil {
		return err
	}
	for a := range before {
		if !p.Resuming && after[a] {
			delete(before, a)
			delete(after, a)
		}
	}
	if !p.Resuming && len(before)+len(after) == 0 && old.EndpointPort == next.EndpointPort {
		return nil
	}
	instance, id, run, err := provisioning.ActiveFirewallAccess(s.Store, p.NodeID)
	if err != nil {
		return err
	}
	var retired []firewall.Flow
	if p.Resuming {
		if err = checkDeferredDomain(ctx, p, run, instance.Host); err != nil {
			return err
		}
		retired, err = obsoleteListeners(ctx, run, id, next.EndpointPort, after)
		if err != nil {
			return err
		}
	} else {
		if old.EndpointPort != next.EndpointPort {
			retired = provisioning.SettingsUFWPortFlows(firewall.UDP, old.EndpointPort)
		}
		for a := range before {
			if !a.Addr().IsValid() {
				retired = append(retired, provisioning.SettingsUFWPortFlows(firewall.TCP, int(a.Port()))...)
				continue
			}
			f, needed, e := provisioning.BoundUFWListenerFlow(a.Addr().String(), firewall.TCP, int(a.Port()))
			if e != nil {
				return e
			}
			if needed {
				retired = append(retired, f)
			}
		}
	}
	if err = provisioning.RetireSettingsUFWListeners(ctx, run, uninstall.Shoes, id, retired); err != nil {
		return err
	}
	if p.Resuming || old.EndpointPort != next.EndpointPort {
		if err = provisioning.EnsureSettingsUFWListener(ctx, run, uninstall.Shoes, instance.Host, id, firewall.UDP, next.EndpointPort); err != nil {
			return err
		}
	}
	for a := range after {
		if !a.Addr().IsValid() {
			opts, e := config.Decode([]byte(next.SettingsJSON))
			if e != nil {
				return e
			}
			if opts.LocalHTTP != "" {
				err = provisioning.EnsureShoesCaddyUFW(ctx, run, run, instance.Host, id, int(a.Port()))
			} else {
				err = provisioning.EnsureSettingsUFWListener(ctx, run, uninstall.Shoes, instance.Host, id, firewall.TCP, int(a.Port()))
			}
			if err != nil {
				return err
			}
			continue
		}
		if err = provisioning.EnsureSettingsBoundUFWListener(ctx, run, uninstall.Shoes, id, a.Addr().String(), firewall.TCP, int(a.Port())); err != nil {
			return err
		}
	}
	return nil
}
func (s SettingsOperation) Apply(ctx context.Context, id util.UUID, p operations.SettingsUpdate, rollback bool) (string, error) {
	return provisioning.ApplyRecoverableVPNSettings(ctx, s.Store, uninstall.Shoes, p.NodeID, p.RecoveryID(), rollback, p.DeferRecoveryCommit || len(p.Related) > 0, func(ctx context.Context) (string, error) {
		if rollback || !p.FirewallPrepared {
			if err := s.firewall(ctx, p, rollback); err != nil {
				return "", err
			}
		}
		c := p.Shoes
		if rollback {
			c = p.PreviousShoes
		}
		if c == nil {
			return "", errors.New("missing settings")
		}
		opts, err := config.Decode([]byte(c.SettingsJSON))
		if err != nil {
			return "", err
		}
		if opts.LocalHTTP != "" {
			st, ok := s.Store.(provisioning.NodeSSHStore)
			if !ok {
				return "", errors.New("missing managed web access")
			}
			script, e := managedweb.ShoesRouteScript(c.EndpointHost, opts.LocalHTTP, opts.Web != nil && opts.Web.Mode == "auto")
			if e != nil {
				return "", e
			}
			if _, e = provisioning.RunNodeScript(ctx, st, p.NodeID, script); e != nil {
				return "", e
			}
		}
		deadline, cancel := context.WithTimeout(ctx, 17*time.Minute)
		defer cancel()
		reason, err := s.send(deadline, id, p, c)
		if err != nil || reason != "" || opts.LocalHTTP == "" || opts.Web == nil || opts.Web.Mode != "auto" {
			return reason, err
		}
		probe, e := caddyCertificateProbe(c.EndpointHost)
		if e != nil {
			return "", e
		}
		st, ok := s.Store.(provisioning.NodeSSHStore)
		if !ok {
			return "", errors.New("missing managed web access")
		}
		for {
			check, end := context.WithTimeout(deadline, 10*time.Second)
			_, err = provisioning.RunNodeScript(provisioning.ObservationContext(check), st, p.NodeID, probe)
			end()
			if err == nil {
				return "", nil
			}
			select {
			case <-deadline.Done():
				return "Caddy did not present a valid certificate for the Shoes domain", nil
			case <-time.After(15 * time.Second):
			}
		}
	})
}
func (s SettingsOperation) send(ctx context.Context, id util.UUID, p operations.SettingsUpdate, c *model.Hysteria2NodeConfig) (string, error) {
	if c == nil || c.NodeID != p.NodeID || c.ConfigVersionMS <= 0 {
		return "", errors.New("invalid Shoes configuration revision")
	}
	return s.dispatch(ctx, id, p, c, nil)
}
func (s SettingsOperation) dispatch(ctx context.Context, id util.UUID, p operations.SettingsUpdate, c *model.Hysteria2NodeConfig, job *operations.CascadeUpdate) (string, error) {
	tunnel, err := s.tunnel(ctx, p.NodeID, job)
	if err != nil {
		return "", err
	}
	rev := uint64(c.ConfigVersionMS)
	ctx, cancel := context.WithTimeout(ctx, 17*time.Minute)
	defer cancel()
	response, err := s.Hub.Request(ctx, p.NodeID, id, &pb.ServerMessage{Type: "edit_server_config", RequestId: protocol.ToProtoUUID(id), EditServerConfig: &pb.EditServerConfig{NodeId: protocol.ToProtoUUID(p.NodeID), Revision: rev, ServerConfig: &pb.ServerConfig{CascadeJson: tunnel, EndpointHost: c.EndpointHost, SettingsJson: []byte(c.SettingsJSON), OutgoingIpv6: c.UseIPv6}}})
	if err != nil {
		return "", err
	}
	reason, err := operations.ValidateSettingsResponse(response, id, p)
	if err != nil || reason != "" {
		return reason, err
	}
	ack := response.GetServerConfigApplyResult()
	if ack.GetDesiredRevision() != rev || ack.GetAppliedRevision() != rev {
		return "", errors.New("Shoes configuration revision mismatch")
	}
	return "", nil
}
func (s SettingsOperation) ConfirmInstalled(ctx context.Context, node, operation util.UUID) error {
	c, err := s.Store.GetHysteria2NodeConfig(node)
	if err != nil {
		return err
	}
	reason, err := s.send(ctx, util.New(), operations.SettingsUpdate{NodeID: node, OperationID: operation, Shoes: &c}, &c)
	if err == nil && reason != "" {
		return errors.New(reason)
	}
	return err
}
func (s SettingsOperation) Publish(p operations.SettingsUpdate) (string, error) {
	n, err := s.Store.GetNode(p.NodeID)
	if err != nil {
		return "", err
	}
	if n.Type != model.NodeTypeNativeShoes || p.Shoes == nil || p.PreviousShoes == nil || p.Shoes.NodeID != p.NodeID {
		return "", errors.New("invalid Shoes settings target")
	}
	current, err := s.Store.GetHysteria2NodeConfig(p.NodeID)
	if err != nil {
		return "", err
	}
	c := *p.Shoes
	if current.ConfigVersionMS == c.ConfigVersionMS && c.SettingsJSON == current.SettingsJSON && c.EndpointHost == current.EndpointHost {
		return "", nil
	}
	if n.Status != model.StatusMaintenance {
		c.AppliedConfigVersionMS = c.ConfigVersionMS
	}
	return "", s.Store.UpdateHysteria2NodeConfig(c, p.PreviousShoes.ConfigVersionMS, p.Network)
}
