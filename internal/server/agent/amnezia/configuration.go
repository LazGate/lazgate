package amnezia

import (
	"context"
	"errors"
	"fmt"
	awgconfig "laz/internal/common/protocol/amnezia/config"
	"net/netip"
	"strings"
	"time"

	commonproto "laz/generated/nodeproto/agentcommon"
	amneziaproto "laz/generated/nodeproto/amnezia"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
	amneziasettings "laz/internal/server/agent/amnezia/settings"
	workqueue "laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
)

type SettingsStore interface {
	amneziasettings.Store
}
type SettingsOperation struct {
	Store SettingsStore
	Hub   *Hub
}

func (s SettingsOperation) Matches(p workqueue.SettingsUpdate) bool { return p.Amnezia != nil }
func (s SettingsOperation) PrepareNetwork(p *workqueue.SettingsUpdate, enabled bool) (string, error) {
	c := *p.Amnezia
	if p.AddressChange != nil && enabled && !c.OutgoingIPv6 && !strings.Contains(c.ClientRouteAllowedIPs, ":") {
		c.ClientRouteAllowedIPs = strings.Trim(c.ClientRouteAllowedIPs+", ::/0", ", ")
	}
	c.OutgoingIPv6 = enabled
	if enabled && c.MTU < 1280 {
		return "Для IPv6 MTU должен быть не меньше 1280", nil
	}
	if !enabled {
		var routes []string
		for _, route := range strings.Split(c.ClientRouteAllowedIPs, ",") {
			if !strings.Contains(route, ":") {
				routes = append(routes, strings.TrimSpace(route))
			}
		}
		c.ClientRouteAllowedIPs = strings.Join(routes, ", ")
	}
	c, err := amneziasettings.Prepare(c)
	if err != nil {
		return err.Error(), nil
	}
	p.Amnezia = &c
	return "", nil
}
func (s SettingsOperation) PrepareFirewall(ctx context.Context, p workqueue.SettingsUpdate) (string, error) {
	return provisioning.ApplyRecoverableVPNSettings(ctx, s.Store, uninstall.Amnezia, p.NodeID, p.RecoveryID(), false, true, func(ctx context.Context) (string, error) {
		return "", s.applyUFW(ctx, *p.Amnezia, p.PreviousAmnezia, p.Network != nil)
	})
}

func (s SettingsOperation) Apply(ctx context.Context, requestID util.UUID, p workqueue.SettingsUpdate, rollback bool) (string, error) {
	return provisioning.ApplyRecoverableVPNSettings(ctx, s.Store, uninstall.Amnezia, p.NodeID, p.RecoveryID(), rollback, p.DeferRecoveryCommit || len(p.Related) > 0, func(ctx context.Context) (string, error) {
		return s.apply(ctx, requestID, p, rollback, false)
	})
}

func (s SettingsOperation) SettingsRecovery(ctx context.Context, p workqueue.SettingsUpdate, action string) (string, error) {
	return provisioning.RunVPNSettingsRecovery(ctx, s.Store, uninstall.Amnezia, p.NodeID, p.RecoveryID(), action)
}

// ConfirmInstalled requests a new correlated ACK from the current agent stream.
func (s SettingsOperation) ConfirmInstalled(ctx context.Context, nodeID, operationID util.UUID) error {
	c, err := s.Store.GetAmneziaWGNodeConfig(nodeID)
	if err != nil {
		return err
	}
	reason, err := s.apply(ctx, util.New(), workqueue.SettingsUpdate{NodeID: nodeID, OperationID: operationID, Amnezia: &c}, false, true)
	if err != nil {
		return err
	}
	if reason != "" {
		return fmt.Errorf("%s", reason)
	}
	return nil
}

func (s SettingsOperation) apply(ctx context.Context, requestID util.UUID, p workqueue.SettingsUpdate, rollback, confirm bool) (reason string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	var response *commonproto.AgentMessage
	c, previous := p.Amnezia, p.PreviousAmnezia
	if rollback {
		c, previous = previous, c
	}
	command, e := amneziasettings.EditServerConfig(*c)
	if e != nil {
		return "Настройки AmneziaWG не прошли проверку", nil
	}
	if rollback {
		if p.Amnezia.OutgoingIPv6 {
			address, err := awgconfig.TunnelIPv6(p.NodeID, p.Amnezia.ServerIPv4)
			if err != nil {
				return "Настройки AmneziaWG не прошли проверку", nil
			}
			command.ServerConfig.ReplacedIpv6Address = address.String() + "/64"
		}
		network, err := netip.ParsePrefix(p.Amnezia.ClientIPv4CIDR)
		address, addressErr := netip.ParseAddr(p.Amnezia.ServerIPv4)
		if err == nil && addressErr == nil {
			command.ServerConfig.ReplacedIpv4Address = netip.PrefixFrom(address, network.Bits()).String()
		}
	}
	if rollback || !p.FirewallPrepared && !confirm {
		if err := s.applyUFW(ctx, *c, previous, p.Network != nil); err != nil {
			return "", err
		}
	}
	response, err = s.Hub.Request(ctx, p.NodeID, requestID, &amneziaproto.ServerMessage{Type: "edit_server_config", RequestId: protocol.ToProtoUUID(requestID), EditServerConfig: command})

	if err != nil {
		return "", err
	}
	reason, err = workqueue.ValidateSettingsResponse(response, requestID, p)
	if err == nil && reason == "" && confirm {
		result := response.GetServerConfigApplyResult()
		expected := uint64(max(c.ConfigVersionMS, 1))
		if result.GetDesiredRevision() != expected || result.GetAppliedRevision() != expected {
			return "", errors.New("agent acknowledged a different configuration revision")
		}
	}
	return reason, err
}
func (s SettingsOperation) Publish(p workqueue.SettingsUpdate) (string, error) {
	current, err := s.Store.GetAmneziaWGNodeConfig(p.NodeID)
	if err != nil {
		return "", err
	}
	c := *p.Amnezia
	if current.ConfigVersionMS == c.ConfigVersionMS {
		return "", nil
	}
	c.AppliedConfigVersionMS = c.ConfigVersionMS
	err = amneziasettings.Publish(s.Store, c, p.PreviousAmnezia.ConfigVersionMS, p.Network)
	var validation amneziasettings.ValidationError
	if errors.As(err, &validation) {
		return validation.Error(), nil
	}
	return "", err
}
