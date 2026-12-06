package cascade

import (
	"context"
	"encoding/json"

	"gopkg.in/yaml.v3"
	domain "laz/internal/common/protocol/cascade"
	hyconfig "laz/internal/common/protocol/hysteria/config"
	awgNative "laz/internal/server/agent/amnezia/native"
	awgSettings "laz/internal/server/agent/amnezia/settings"
	hySettings "laz/internal/server/agent/hysteria/settings"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
	"laz/internal/server/common/model"
)

func (s *Service) Apply(ctx context.Context, p operations.CascadeUpdate) error {
	p.UpdateTunnel, p.UpdateRouting = true, true
	if !p.Detach {
		if err := s.ApplyTunnel(ctx, p); err != nil {
			return err
		}
	}
	if err := s.ApplyRouting(ctx, p); err != nil {
		return err
	}
	if p.Detach {
		return s.ApplyTunnel(ctx, p)
	}
	return nil
}

func (s *Service) ApplyRouting(ctx context.Context, p operations.CascadeUpdate) error {
	v, err := decode(p)
	if err != nil {
		return err
	}
	if v.Hysteria {
		return s.applyHysteria(ctx, p)
	}
	if p.Detach {
		node, err := s.Store.GetNode(p.NodeID)
		if err != nil {
			return err
		}
		component := uninstall.Amnezia
		if node.Type == model.NodeTypeNativeMasque {
			component = uninstall.Masque
		}
		script, err := uninstall.DetachScript(component)
		if err != nil {
			return err
		}
		_, err = s.runOperation(ctx, p, script)
		return err
	}

	b, err := s.Store.GetAmneziaWGNodeConfig(p.Plan.Link.ExitNodeID)
	if err != nil {
		return err
	}
	if p.ExitAmnezia != nil {
		b = *p.ExitAmnezia
	}
	var sources []domain.LinuxSource
	for _, id := range v.Sources {
		if p.Detach && id == p.NodeID {
			continue
		}
		n, err := s.Store.GetNode(id)
		if err != nil {
			return err
		}
		if n.Status == model.StatusMaintenance || n.Status == model.StatusDeleted {
			continue
		}
		if !p.SettingsRecovery.IsZero() {
			if _, enrolled := settingsRoutingComponent(p, n.Type); !enrolled {
				continue
			}
		}
		policy := p.Plan.Membership.Policy
		if id != p.NodeID {
			for _, member := range v.State.Memberships {
				if member.NodeID == id {
					policy = member.Policy
				}
			}
		}
		src := domain.LinuxSource{Name: "amnezia", Interface: "awg0", Policy: policy}
		if n.Type == model.NodeTypeNativeMasque {
			src.Name = "masque"
			src.Interface = "masque0"
			src.LocalUser = "masque"
		}
		if err := s.prepareTunnelTransit(ctx, p, id, src.Name, b.OutgoingIPv6); err != nil {
			return err
		}
		sources = append(sources, src)
	}
	script := "set -eu\numask 077\n" + cascadeLock + installBinaryScript(s.DownloadBase) + writeFile("/etc/systemd/system/lazgate-cascade-routing.service", routingUnit)
	script += writeFile("/etc/systemd/system/lazgate-cascade-utils.service", geoIPUnit)
	for _, spec := range domain.Participants {
		found := false
		for _, source := range sources {
			if source.Name != spec.Name {
				continue
			}
			found = true
			raw, e := json.Marshal(domain.Participant{Version: domain.SchemaVersion, Source: source, IPv6: b.OutgoingIPv6})
			if e != nil {
				return e
			}
			script += writeFile(spec.Target, string(raw))
			script += "ln -sfn " + provisioning.ShellQuote(spec.Target) + " " + provisioning.ShellQuote(domain.Directory+"/"+spec.Link) + "\n"
		}
		if !found {
			script += "rm -f " + provisioning.ShellQuote(domain.Directory+"/"+spec.Link) + "\n"
			service := "awg-quick@awg0"
			if spec.Name == "masque" {
				service = "laz-masque"
			}
			script += "rm -f /etc/systemd/system/" + service + ".service.d/60-lazgate-cascade.conf\n"
		}
	}
	for _, src := range sources {
		service := "awg-quick@awg0"
		if src.Name == "masque" {
			service = "laz-masque"
		}
		script += writeFile("/etc/systemd/system/"+service+".service.d/60-lazgate-cascade.conf", sourceDependency)
	}
	if p.Detach {
		n, _ := s.Store.GetNode(p.NodeID)
		service := "awg-quick@awg0"
		if n.Type == model.NodeTypeNativeMasque {
			service = "laz-masque"
		}
		script += "rm -f /etc/systemd/system/" + service + ".service.d/60-lazgate-cascade.conf\n"
	}
	script += "systemctl daemon-reload\nsystemctl enable awg-quick@lz-awg-out lazgate-cascade-routing.service\n"
	script += "/usr/local/bin/lazgate-cascade-utils --lock-fd 9 update\nflock -u 9\n"
	script += "systemctl enable lazgate-cascade-utils.service\nsystemctl restart --no-block lazgate-cascade-utils.service\n"
	if !p.Reapply {
		script += resumeSources(p)
	}
	_, err = s.runOperation(ctx, p, script)
	return err
}

func (s *Service) applyHysteria(ctx context.Context, p operations.CascadeUpdate) error {
	base, err := s.runOperation(ctx, p, "set -eu\ncat /etc/hysteria/config.yaml\n")
	if err != nil {
		return err
	}
	if p.Detach {
		var current map[string]any
		if err = yaml.Unmarshal([]byte(base), &current); err != nil {
			return err
		}
		if err = hyconfig.StripCascade(current); err != nil {
			return err
		}
		raw, e := yaml.Marshal(current)
		if e != nil {
			return e
		}
		_, err := s.runOperation(ctx, p, "set -eu\n"+writeFile("/etc/hysteria/config.yaml", string(raw))+`hy_user=$(systemctl show hysteria-server -p User --value)
chown "${hy_user:-root}" /etc/hysteria/config.yaml
systemctl daemon-reload
systemctl restart hysteria-server
systemctl is-active --quiet hysteria-server
`)
		return err
	}
	rendered, err := hySettings.CascadeConfiguration([]byte(base), p.Plan.Membership.Policy, Countries())
	if err != nil {
		return err
	}
	_, err = s.runOperation(ctx, p, "set -eu\n"+writeFile("/etc/hysteria/config.yaml", string(rendered))+"hy_user=$(systemctl show hysteria-server -p User --value)\nchown \"${hy_user:-root}\" /etc/hysteria/config.yaml\nsystemctl restart hysteria-server\n")
	return err
}

func (s *Service) ApplyTunnel(ctx context.Context, p operations.CascadeUpdate) error {
	v, err := decode(p)
	if err != nil {
		return err
	}
	if p.Detach {
		if !p.RemoveLink {
			return nil
		}
		script := "set -eu\n"
		if v.Hysteria {
			script += "rm -f /etc/hysteria/lazgate-cascade-client.yaml /etc/systemd/system/hysteria-server.service.d/60-lazgate-cascade.conf\nsystemctl daemon-reload\nsystemctl restart hysteria-server\n"
		} else {
			node, readErr := s.Store.GetNode(p.NodeID)
			if readErr != nil {
				return readErr
			}
			component := uninstall.Amnezia
			if node.Type == model.NodeTypeNativeMasque {
				component = uninstall.Masque
			}
			detach, renderErr := uninstall.DetachScript(component)
			if renderErr != nil {
				return renderErr
			}
			script += detach
		}
		_, err = s.runOperation(ctx, p, script)
		return err
	}
	if !v.Hysteria {
		b, err := s.Store.GetAmneziaWGNodeConfig(p.Plan.Link.ExitNodeID)
		if err != nil {
			return err
		}
		if p.ExitAmnezia != nil {
			b = *p.ExitAmnezia
		}
		m, err := s.Store.GetAmneziaWGConnectionMaterial(p.Plan.Link.ConnectionID)
		if err != nil {
			return err
		}
		conf, err := awgSettings.CascadeClient(b, m)
		if err != nil {
			return err
		}
		if err := s.checkTunnelEgress(ctx, p, b.EndpointHost, b.EndpointPort); err != nil {
			return err
		}
		if p.UpdateTunnel {
			if provisioning.HasStages(ctx) {
				run := func(ctx context.Context, script string) (string, error) { return s.runOperation(ctx, p, script) }
				deps := append(append([]provisioning.Dependency{}, provisioning.BaseDependencies...), awgNative.Dependencies...)
				dependencyStage := provisioning.DependencyStage(deps)
				dependencyStage.ID = "cascade-amnezia-dependencies"
				if err := provisioning.RunStage(ctx, run, dependencyStage); err != nil {
					return err
				}
				if err := awgNative.RunModuleStages(ctx, run, "cascade-amnezia-"); err != nil {
					return err
				}
			} else if _, err = s.runOperation(ctx, p, awgNative.CascadePackagesScript()); err != nil {
				return err
			}
		}
		_, err = s.runOperation(ctx, p, "set -eu\numask 077\n"+cascadeLock+writeFile("/etc/amnezia/amneziawg/lz-awg-out.conf", conf)+syncTunnelScript)
		return err
	}
	c, err := s.Store.GetHysteria2NodeConfig(p.Plan.Link.ExitNodeID)
	if err != nil {
		return err
	}
	if p.ExitHysteria != nil {
		c = *p.ExitHysteria
	}
	m, err := s.Store.GetHysteria2ConnectionMaterial(p.Plan.Link.ConnectionID)
	if err != nil {
		return err
	}
	raw, err := hySettings.CascadeClient(c, p.Plan.Link.ConnectionID, m)
	if err != nil {
		return err
	}
	if err := s.checkTunnelEgress(ctx, p, c.EndpointHost, c.EndpointPort); err != nil {
		return err
	}
	dropin := "[Service]\nExecStart=\nExecStart=/usr/local/bin/hysteria server -c /etc/hysteria/config.yaml --client-config /etc/hysteria/lazgate-cascade-client.yaml\n"
	script := "set -eu\numask 077\n" + writeFile("/etc/hysteria/lazgate-cascade-client.yaml", string(raw)) + writeFile("/etc/systemd/system/hysteria-server.service.d/60-lazgate-cascade.conf", dropin)
	script += "hy_user=$(systemctl show hysteria-server -p User --value)\nchown \"${hy_user:-root}\" /etc/hysteria/lazgate-cascade-client.yaml\nsystemctl daemon-reload\nsystemctl restart hysteria-server\n"
	if p.Plan.CreateLink {
		script += "if test -f /var/lib/lazgate/release-baselines/hysteria-agent.json; then \n" + provisioning.MigrationBaselineScript("hysteria-cascade", "/var/lib/lazgate/release-baselines/hysteria-agent.json", "/usr/local/bin/lazgate-hysteria-agent") + "fi\n"
	}
	_, err = s.runOperation(ctx, p, script)
	return err
}

// syncconf preserves the device and its routing rules while replacing peers.
const syncTunnelScript = `systemctl enable awg-quick@lz-awg-out
if ip link show lz-awg-out >/dev/null 2>&1; then
 tmp=$(mktemp)
 trap 'rm -f "$tmp"' EXIT
 awg-quick strip /etc/amnezia/amneziawg/lz-awg-out.conf > "$tmp"
 # A fresh peer must confirm the new endpoint and keys, not an old session.
 for peer in $(awg show lz-awg-out peers); do awg set lz-awg-out peer "$peer" remove; done
 awg syncconf lz-awg-out "$tmp"
 # Address and MTU are awg-quick properties, not part of syncconf.
 addresses=$(awk -F= '/^[[:space:]]*Address[[:space:]]*=/ {gsub(/[[:space:]]/, "", $2); gsub(/,/, " ", $2); print $2}' /etc/amnezia/amneziawg/lz-awg-out.conf)
 old_addresses=$(ip -o address show dev lz-awg-out scope global | awk '{print $4}')
 # Keep an address on the interface: flushing the last IPv4 address also
 # removes device routes from policy tables on Linux.
 for address in $addresses; do ip address replace "$address" dev lz-awg-out; done
 for address in $old_addresses; do
  case " $addresses " in *" $address "*) ;; *) ip address del "$address" dev lz-awg-out ;; esac
 done
 mtu=$(awk -F= '/^[[:space:]]*MTU[[:space:]]*=/ {gsub(/[[:space:]]/, "", $2); print $2}' /etc/amnezia/amneziawg/lz-awg-out.conf)
 if test -n "$mtu"; then ip link set dev lz-awg-out mtu "$mtu"; fi
else
 systemctl start awg-quick@lz-awg-out
fi
`

func (s *Service) VerifyRouting(ctx context.Context, p operations.CascadeUpdate) error {
	v, err := decode(p)
	if err != nil {
		return err
	}
	script := "set -eu\n"
	if v.Hysteria {
		script += "# Verify cascade routing\nsystemctl is-active --quiet hysteria-server\n"
	} else if !p.Detach || !p.RemoveLink {
		active := false
		for _, id := range v.Sources {
			if p.Detach && id == p.NodeID {
				continue
			}
			n, e := s.Store.GetNode(id)
			if e != nil {
				return e
			}
			active = active || (n.Status != model.StatusMaintenance && n.Status != model.StatusDeleted)
		}
		if active {
			script += "test -s /etc/lazgate-cascade/conf.json\nip -4 rule show | grep -q 'lookup 51823'\niptables -w 10 -t mangle -C PREROUTING -j LZC_IN\n"
		} else {
			script += "if iptables -w 10 -t mangle -C PREROUTING -j LZC_IN 2>/dev/null; then exit 1; fi\n"
		}
	}
	if !v.Hysteria && (!p.Detach || !p.RemoveLink) {
		script += uninstall.FinishScript(uninstall.Cascade)
		script += "if test -f /var/lib/lazgate/release-baselines/cascade.json; then \n" + provisioning.MigrationBaselineScript("cascade", "/var/lib/lazgate/release-baselines/cascade.json", "/usr/local/bin/lazgate-cascade-utils") + "fi\n"
	}
	_, err = s.runOperation(ctx, p, script)
	return err
}
