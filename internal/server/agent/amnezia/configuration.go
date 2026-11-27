package amnezia

import (
	"context"
	"errors"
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
func (s SettingsOperation) Apply(ctx context.Context, requestID util.UUID, p workqueue.SettingsUpdate, rollback bool) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	var response *commonproto.AgentMessage
	var err error
	c := p.Amnezia
	if rollback {
		c = p.PreviousAmnezia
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
	response, err = s.Hub.Request(ctx, p.NodeID, requestID, &amneziaproto.ServerMessage{Type: "edit_server_config", RequestId: protocol.ToProtoUUID(requestID), EditServerConfig: command})

	if err != nil {
		return "", err
	}
	return workqueue.ValidateSettingsResponse(response, requestID, p)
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
