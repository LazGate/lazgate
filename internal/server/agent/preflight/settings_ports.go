package preflight

import (
	"context"
	"encoding/json"
	"fmt"
	"laz/internal/common/protocol/masque/config"
	shoesconfig "laz/internal/common/protocol/shoes/config"
	awgsettings "laz/internal/server/agent/amnezia/settings"
	hysettings "laz/internal/server/agent/hysteria/settings"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
)

func (s Service) ports(ctx context.Context, r *Report, p operations.SettingsUpdate) {
	node, err := s.Store.GetNode(p.NodeID)
	if err != nil || node.Status == model.StatusMaintenance {
		return
	}
	plan := Installation{Name: node.Name, AllowedPorts: map[string]map[int]bool{"tcp": {}, "udp": {}}}
	switch {
	case p.Shoes != nil:
		old, e := s.Store.GetHysteria2NodeConfig(p.NodeID)
		if e != nil {
			return
		}
		before, e := shoesconfig.Decode([]byte(old.SettingsJSON))
		if e != nil {
			return
		}
		next, e := shoesconfig.Decode([]byte(p.Shoes.SettingsJSON))
		if e != nil {
			return
		}
		plan.Ports = ShoesPorts(next, true)
		for _, port := range ShoesPorts(before, true) {
			plan.AllowedPorts[port.Protocol][port.Number] = true
		}
		plan.ValidatePort = func(index, port int) error {
			_, e := ShoesPort(next, plan.Ports[index].Field, port)
			return e
		}
	case p.Hysteria != nil:
		old, e := s.Store.GetHysteria2NodeConfig(p.NodeID)
		if e != nil {
			return
		}
		before, e := hysettings.Settings(old)
		if e != nil {
			return
		}
		settings, e := hysettings.Settings(*p.Hysteria)
		if e != nil {
			return
		}
		plan.Ports = HysteriaPorts(&settings, p.Hysteria.EndpointPort)
		for _, port := range HysteriaPorts(&before, old.EndpointPort) {
			plan.AllowedPorts[port.Protocol][port.Number] = true
		}
		plan.ValidatePort = func(index int, port int) error {
			copy := *p.Hysteria
			if index == 0 {
				copy.EndpointPort = port
			}
			config := HysteriaPort(settings, plan.Ports[index].Field, port)
			raw, e := json.Marshal(config)
			if e != nil {
				return e
			}
			copy.SettingsJSON = string(raw)
			if _, e = hysettings.Settings(copy); e != nil {
				return e
			}
			candidate := p
			candidate.Hysteria = &copy
			state, e := s.state(ctx)
			if e != nil {
				return e
			}
			return s.Compatibility(candidate, state)
		}
	case p.Amnezia != nil:
		old, e := s.Store.GetAmneziaWGNodeConfig(p.NodeID)
		if e != nil {
			return
		}
		plan.Ports = []Port{{"udp", p.Amnezia.ListenPort, "endpoint_port"}}
		plan.AllowedPorts["udp"][old.ListenPort] = true
		plan.ValidatePort = func(_ int, port int) error {
			copy := *p.Amnezia
			copy.EndpointPort = port
			copy.ListenPort = port
			_, e := awgsettings.Prepare(copy)
			if e != nil {
				return e
			}
			candidate := p
			candidate.Amnezia = &copy
			state, e := s.state(ctx)
			if e != nil {
				return e
			}
			return s.Compatibility(candidate, state)
		}
	case p.Masque != nil:
		old, e := s.Store.GetMasqueNodeConfig(p.NodeID)
		if e != nil {
			return
		}
		before, e := config.Decode([]byte(old.SettingsJSON))
		if e != nil {
			return
		}
		candidate, e := config.Decode([]byte(p.Masque.SettingsJSON))
		if e != nil {
			return
		}
		for _, l := range before.Listeners {
			proto := "tcp"
			if l.Transport == config.HTTP3 {
				proto = "udp"
			}
			plan.AllowedPorts[proto][l.Port] = true
		}
		for i, l := range candidate.Listeners {
			proto := "tcp"
			if l.Transport == config.HTTP3 {
				proto = "udp"
			}
			plan.Ports = append(plan.Ports, Port{proto, l.Port, fmt.Sprintf("settings.listeners.%d.port", i)})
		}
		plan.ValidatePort = func(index, port int) error {
			copy := candidate
			copy.Listeners = append(copy.Listeners[:0:0], candidate.Listeners...)
			copy.Listeners[index].Port = port
			return config.Validate(copy)
		}
	default:
		return
	}
	changed := false
	for _, port := range plan.Ports {
		if !plan.AllowedPorts[port.Protocol][port.Number] {
			changed = true
		}
	}
	if !changed {
		return
	}
	// A live inventory is required for a concrete free-port recommendation.
	checkPorts(ctx, r, plan, func(ctx context.Context, script string) (string, error) {
		if s.Run != nil {
			return s.Run(ctx, p.NodeID, script)
		}
		return provisioning.RunNodeScript(ctx, s.Store, p.NodeID, script)
	}, r.OK)
}
