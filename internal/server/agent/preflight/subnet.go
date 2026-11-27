package preflight

import (
	"context"
	"encoding/json"
	"errors"
	masqueconfig "laz/internal/common/protocol/masque/config"
	awgsettings "laz/internal/server/agent/amnezia/settings"
	domain "laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	"net/netip"
)

func (s Service) recommendSubnet(ctx context.Context, p operations.SettingsUpdate, state domain.State, c *Check) {
	c.Recommendation = "Для безопасного предложения подсети нужны актуальные маршруты и проверка всех подключений. Исправьте пересечение в настройках указанных серверов и повторите проверку."
	if p.Amnezia == nil {
		return
	}
	node, err := s.Store.GetNode(p.NodeID)
	if err != nil || node.Status == model.StatusMaintenance {
		return
	}
	var out string
	if s.Run != nil {
		out, err = s.Run(ctx, p.NodeID, "ip -j -4 route show table all")
	} else {
		out, err = provisioning.RunNodeScript(ctx, s.Store, p.NodeID, "ip -j -4 route show table all")
	}
	if err != nil {
		return
	}
	var rows []struct {
		Dst string `json:"dst"`
	}
	if json.Unmarshal([]byte(out), &rows) != nil {
		return
	}
	blocked := []netip.Prefix{}
	for _, row := range rows {
		if row.Dst == "default" || row.Dst == "" {
			continue
		}
		prefix, e := netip.ParsePrefix(row.Dst)
		if e != nil {
			a, e := netip.ParseAddr(row.Dst)
			if e != nil {
				return
			}
			prefix = netip.PrefixFrom(a, a.BitLen())
		}
		blocked = append(blocked, prefix)
	}
	// Saved subnets also cover offline participants and dormant interfaces.
	for _, n := range s.Store.ListNodes() {
		if n.Status == model.StatusDeleted || n.ID == p.NodeID {
			continue
		}
		if n.Type == model.NodeTypeNativeAmneziaWG {
			cfg, e := s.Store.GetAmneziaWGNodeConfig(n.ID)
			if e != nil {
				return
			}
			prefix, e := netip.ParsePrefix(cfg.ClientIPv4CIDR)
			if e != nil {
				return
			}
			blocked = append(blocked, prefix)
		}
		if n.Type == model.NodeTypeNativeMasque {
			c, e := s.Store.GetMasqueNodeConfig(n.ID)
			if e != nil {
				return
			}
			cfg, e := masqueconfig.Decode([]byte(c.SettingsJSON))
			if e != nil {
				return
			}
			if cfg.IP.Enabled {
				prefix, e := netip.ParsePrefix(cfg.IP.IPv4Pool)
				if e != nil {
					return
				}
				blocked = append(blocked, prefix)
			}
		}
	}
	materials, err := s.Store.ListAmneziaWGConnectionMaterials(p.NodeID)
	if err != nil {
		return
	}
	original, err := netip.ParsePrefix(p.Amnezia.ClientIPv4CIDR)
	if err != nil {
		return
	}
	candidate, ok := SuggestSubnet(original.Bits(), blocked, func(prefix netip.Prefix) error {
		copy := *p.Amnezia
		copy.ClientIPv4CIDR = prefix.String()
		copy.ServerIPv4 = prefix.Addr().Next().String()
		for _, m := range materials {
			address, e := netip.ParseAddr(m.AssignedIPv4)
			if e != nil || !prefix.Contains(address) || address.String() == copy.ServerIPv4 {
				return errors.New("existing client address is outside the candidate subnet")
			}
		}
		if _, e := awgsettings.Candidate(s.Store, copy, copy.ConfigVersionMS); e != nil {
			return e
		}
		next := p
		next.Amnezia = &copy
		return s.Compatibility(next, state)
	})
	if ok {
		c.Field = "server_ipv4"
		c.Values = map[string]string{"subnet": candidate.String(), "address": candidate.Addr().Next().String()}
		c.Recommendation = "Укажите подсеть {subnet} и адрес сервера {address}. Вариант проверен по текущей конфигурации и известным сетям. После изменения повторите проверку."
	}
}
