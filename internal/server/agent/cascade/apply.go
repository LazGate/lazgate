package cascade

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	domain "laz/internal/common/protocol/cascade"
	hyconfig "laz/internal/common/protocol/hysteria/config"
	"laz/internal/common/util"
	awgNative "laz/internal/server/agent/amnezia/native"
	awgSettings "laz/internal/server/agent/amnezia/settings"
	hySettings "laz/internal/server/agent/hysteria/settings"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
	"laz/internal/server/common/model"

	"gopkg.in/yaml.v3"
)

func (s *Service) Apply(ctx context.Context, p operations.CascadeUpdate) error {
	p.UpdateTunnel, p.UpdateRouting = true, true
	if !p.Detach {
		if err := s.ApplyTunnel(ctx, p); err != nil {
			return err
		}
	}
	if !p.Detach {
		if err := s.ApplyFirewall(ctx, p); err != nil {
			return err
		}
	}
	if err := s.ApplyRouting(ctx, p); err != nil {
		return err
	}
	if p.Detach {
		if err := s.ApplyFirewall(ctx, p); err != nil {
			return err
		}
		return s.ApplyTunnel(ctx, p)
	}
	return nil
}

func (s *Service) routingSources(p operations.CascadeUpdate, v snapshot) ([]domain.LinuxSource, []util.UUID, bool, error) {
	b, err := s.Store.GetAmneziaWGNodeConfig(p.Plan.Link.ExitNodeID)
	if err != nil {
		return nil, nil, false, err
	}
	if p.ExitAmnezia != nil {
		b = *p.ExitAmnezia
	}
	var sources []domain.LinuxSource
	var sourceIDs []util.UUID
	for _, id := range v.Sources {
		if p.Detach && id == p.NodeID {
			continue
		}
		n, err := s.Store.GetNode(id)
		if err != nil {
			return nil, nil, false, err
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
		sources = append(sources, src)
		sourceIDs = append(sourceIDs, id)
	}
	return sources, sourceIDs, b.OutgoingIPv6, nil
}

func (s *Service) ApplyFirewall(ctx context.Context, p operations.CascadeUpdate) error {
	v, err := decode(p)
	if err != nil || v.Hysteria || p.Deferred {
		return err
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
		script, err := uninstall.DetachFirewallScript(component)
		if err != nil {
			return err
		}
		output, err := s.runOperation(ctx, p, script)
		return provisioning.RecordUFWRemovals(ctx, output, err)
	}
	sources, ids, ipv6, err := s.routingSources(p, v)
	if err != nil {
		return err
	}
	for i, src := range sources {
		if err := s.prepareTunnelTransit(ctx, p, ids[i], src.Name, ipv6); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) ApplyRouting(ctx context.Context, p operations.CascadeUpdate) error {
	v, err := decode(p)
	if err != nil {
		return err
	}
	if p.Shoes {
		if p.UpdateTunnel && !p.Detach {
			return nil
		}
		return s.applyShoes(ctx, p)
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
		// Detach removes the service override after stopping a marked MASQUE
		// instance. The operation backup decides whether it should run again.
		output, err := s.runOperation(ctx, p, script+resumeSources(p))
		return provisioning.RecordUFWRemovals(ctx, output, err)
	}

	sources, _, ipv6, err := s.routingSources(p, v)
	if err != nil {
		return err
	}
	masque := slices.ContainsFunc(sources, func(src domain.LinuxSource) bool { return src.Name == "masque" })
	if len(sources) > 0 {
		if _, err := s.runOperation(ctx, p, "set -eu\n"+transportPreflight(masque, "")+awgTransportCheck); err != nil {
			return err
		}
	}
	script := "set -eu\numask 077\n" + installBinaryScript(s.DownloadBase) + cascadeLock + transportPreflight(masque, " --lock-fd 9") + awgTransportCheck + "masque_restart=0\n" + writeFile("/etc/systemd/system/lazgate-cascade-routing.service", routingUnit)
	script += writeFile("/etc/systemd/system/lazgate-cascade-utils.service", geoIPUnit)
	script += writeRestartDropIn("lazgate-cascade-routing", domain.RoutingRestartDependency)
	for _, spec := range domain.Participants {
		found := false
		for _, source := range sources {
			if source.Name != spec.Name {
				continue
			}
			found = true
			raw, e := json.Marshal(domain.Participant{Version: domain.SchemaVersion, Source: source, IPv6: ipv6})
			if e != nil {
				return e
			}
			script += writeFile(spec.Target, string(raw))
			script += "ln -sfn " + util.ShellQuote(spec.Target) + " " + util.ShellQuote(domain.Directory+"/"+spec.Link) + "\n"
		}
		if !found {
			if spec.Name == "masque" {
				script += stopMasqueForTransportChange("")
			}
			script += "rm -f " + util.ShellQuote(domain.Directory+"/"+spec.Link) + "\n"
			service := "awg-quick@awg0"
			if spec.Name == "masque" {
				service = "laz-masque"
			}
			script += "rm -f /etc/systemd/system/" + service + ".service.d/60-lazgate-cascade.conf\n"
			script += checkRestartDropIn(service, domain.SourceRestartDependency)
			script += "rm -f " + util.ShellQuote(restartDropInPath(service)) + "\n"
		}
	}
	for _, src := range sources {
		if src.Name == "masque" {
			script += stopMasqueForTransportChange(domain.MasqueTransportUnit)
			script += writeFile(domain.MasqueCascadeDropIn, domain.MasqueTransportUnit)
			script += writeRestartDropIn("laz-masque", domain.SourceRestartDependency)
		} else {
			script += writeFile("/etc/systemd/system/awg-quick@awg0.service.d/60-lazgate-cascade.conf", domain.SourceDependency)
			script += writeRestartDropIn("awg-quick@awg0", domain.SourceRestartDependency)
		}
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
	update := "/usr/local/bin/lazgate-cascade-utils --lock-fd 9"
	if p.UpdateTunnel {
		update += " --keep-guard-on-error"
	}
	script += update + " update\nflock -u 9\n"
	script += "systemctl enable lazgate-cascade-utils.service\nsystemctl restart --no-block lazgate-cascade-utils.service\n"
	if !p.Reapply {
		script += resumeSources(p)
	}
	if p.Reapply {
		script += "if test \"$masque_restart\" = 1; then flock -u 7; systemctl start laz-masque; fi\n"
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

func (s *Service) applyShoes(ctx context.Context, p operations.CascadeUpdate) error {
	if p.Deferred {
		return nil
	}
	if s.ApplyShoes == nil {
		return fmt.Errorf("Shoes management unavailable")
	}
	if !p.Detach {
		c, e := s.Store.GetHysteria2NodeConfig(p.Plan.Link.ExitNodeID)
		if e != nil {
			return e
		}
		if p.ExitHysteria != nil {
			c = *p.ExitHysteria
		}
		if e = s.checkTunnelEgress(ctx, p, c.EndpointHost, c.EndpointPort); e != nil {
			return e
		}
	}
	return s.ApplyShoes(ctx, p)
}
func (s *Service) ApplyTunnel(ctx context.Context, p operations.CascadeUpdate) error {
	if p.Shoes {
		if p.Detach {
			return nil
		}
		return s.applyShoes(ctx, p)
	}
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
		output, err := s.runOperation(ctx, p, script)
		return provisioning.RecordUFWRemovals(ctx, output, err)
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
		masque := slices.Contains(p.ActiveServices, "laz-masque")
		if p.ActiveServices == nil {
			for _, id := range v.Sources {
				n, e := s.Store.GetNode(id)
				if e != nil {
					return e
				}
				masque = masque || (n.Type == model.NodeTypeNativeMasque && n.Status != model.StatusMaintenance && n.Status != model.StatusDeleted)
			}
		}
		if _, err = s.runOperation(ctx, p, "set -eu\n"+transportPreflight(masque, "")); err != nil {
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
		script := "set -eu\numask 077\n" + installBinaryScript(s.DownloadBase) + cascadeLock +
			"/usr/local/bin/lazgate-cascade-utils --lock-fd 9 guard\n" + writeTunnelConfig(conf) + syncTunnelScript + awgTransportCheck
		if !p.UpdateRouting {
			// A settings edit or rotation may change the WAN path without
			// changing the set of participants or their routing policies.
			script += "/usr/local/bin/lazgate-cascade-utils --lock-fd 9 --keep-guard-on-error reapply\n"
		}
		_, err = s.runOperation(ctx, p, script)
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

func transportPreflight(masque bool, lock string) string {
	script := `if test -x /usr/local/bin/lazgate-cascade-utils; then
 /usr/local/bin/lazgate-cascade-utils` + lock + ` check-transport || { echo 'Cascade transport check failed; update the cascade utility or resolve the reported policy conflict' >&2; exit 1; }
fi
`
	if masque {
		script += domain.MasqueTransportCheck + " || { echo 'MASQUE transport marking preflight failed; update the MASQUE server or inspect SO_MARK permissions' >&2; exit 1; }\n"
	}
	return script
}

func stopMasqueForTransportChange(target string) string {
	check := "test -f " + domain.MasqueCascadeDropIn
	if target != "" {
		check = "! printf '%s' " + util.ShellQuote(target) + " | cmp -s - " + domain.MasqueCascadeDropIn
	}
	known := "printf '%s' " + util.ShellQuote(domain.SourceDependency) + " | cmp -s - " + domain.MasqueCascadeDropIn
	marked := "printf '%s' " + util.ShellQuote(domain.MasqueTransportUnit) + " | cmp -s - " + domain.MasqueCascadeDropIn
	return "if test -L " + domain.MasqueCascadeDropIn + "; then echo 'Unsafe MASQUE cascade override' >&2; exit 1; fi\n" +
		"if " + check + "; then\n" +
		" if test -f " + domain.MasqueCascadeDropIn + " && ! { " + known + " || " + marked + "; }; then echo 'Unrecognized MASQUE cascade override' >&2; exit 1; fi\n" +
		" if systemctl is-active --quiet laz-masque; then systemctl stop laz-masque; masque_restart=1; fi\nfi\n"
}

var awgTransportCheck = fmt.Sprintf(`actual=$(awg show lz-awg-out fwmark) || { echo 'Cannot read Amnezia FwMark on lz-awg-out' >&2; exit 1; }
echo 'lz-awg-out expected FwMark %#x, actual' "$actual"
test "$actual" = '%#x' || { echo 'Amnezia transport FwMark mismatch' >&2; exit 1; }
`, domain.TransportMark, domain.TransportMark)

func writeTunnelConfig(conf string) string {
	return fmt.Sprintf(`(
test -d /etc/amnezia/amneziawg || install -d -m 700 /etc/amnezia/amneziawg
tmp=$(mktemp %s.XXXXXX)
trap 'rm -f "$tmp"' EXIT
printf '%%s' %s > "$tmp"
sync -f "$tmp"
mv -fT "$tmp" %s
sync -f %s
)
`, tunnelConfigPath, util.ShellQuote(conf), tunnelConfigPath, tunnelConfigPath)
}

// syncconf preserves the device and its routing rules while replacing peers.
const syncTunnelScript = `systemctl enable awg-quick@lz-awg-out
mtu=$(awk -F= '/^[[:space:]]*MTU[[:space:]]*=/ {gsub(/[[:space:]]/, "", $2); print $2}' /etc/amnezia/amneziawg/lz-awg-out.conf)
case "$mtu" in ""|*[!0-9]*) echo 'Invalid lz-awg-out MTU in awg-quick configuration' >&2; exit 1 ;; esac
if ip link show lz-awg-out >/dev/null 2>&1; then
 tmp=$(mktemp)
 trap 'rm -f "$tmp"' EXIT
 awg-quick strip /etc/amnezia/amneziawg/lz-awg-out.conf > "$tmp"
 # A fresh peer must confirm the new endpoint and keys, not an old session.
 for peer in $(awg show lz-awg-out peers); do awg set lz-awg-out peer "$peer" remove; done
 awg syncconf lz-awg-out "$tmp"
 # Address and MTU are awg-quick properties, not part of syncconf.
 # Set MTU before adding IPv6 addresses. Routing will calculate the effective
 # value under its guard using the endpoint actually selected by awg.
 ip link set dev lz-awg-out mtu "$mtu"
 addresses=$(awk -F= '/^[[:space:]]*Address[[:space:]]*=/ {gsub(/[[:space:]]/, "", $2); gsub(/,/, " ", $2); print $2}' /etc/amnezia/amneziawg/lz-awg-out.conf)
 old_addresses=$(ip -o address show dev lz-awg-out scope global | awk '{print $4}')
 # Keep an address on the interface: flushing the last IPv4 address also
 # removes device routes from policy tables on Linux.
 for address in $addresses; do ip address replace "$address" dev lz-awg-out; done
 for address in $old_addresses; do
  case " $addresses " in *" $address "*) ;; *) ip address del "$address" dev lz-awg-out ;; esac
 done
else
 systemctl start awg-quick@lz-awg-out
fi
actual_mtu=$(ip -o link show dev lz-awg-out | awk '{for (i=1;i<NF;i++) if ($i=="mtu") {print $(i+1); exit}}')
test "$actual_mtu" = "$mtu" || { echo "lz-awg-out MTU mismatch: expected $mtu, actual $actual_mtu" >&2; exit 1; }
echo "lz-awg-out MTU verified: $actual_mtu"
`

func (s *Service) VerifyRouting(ctx context.Context, p operations.CascadeUpdate) error {
	return s.verifyRouting(ctx, p, !p.Detach)
}

// Rollback verifies the previous installation, which may have an older
// procedure version. It must not publish the failed installation as complete.
func (s *Service) verifyRouting(ctx context.Context, p operations.CascadeUpdate, finish bool) error {
	v, err := decode(p)
	if err != nil {
		return err
	}
	script := "set -eu\n"
	if v.Hysteria {
		if p.Shoes {
			_, err = s.runOperation(ctx, p, checkShoes)
			return err
		}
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
			script += "/usr/local/bin/lazgate-cascade-utils verify-transport\n"
			script += "masque_before=" + util.ShellQuote(backupDir(p)+"/active-laz-masque") + "\n" + verifyMasqueTransport
		} else {
			script += "if iptables -w 10 -t mangle -C PREROUTING -j LZC_IN 2>/dev/null; then exit 1; fi\n"
		}
	}
	if !v.Hysteria && finish {
		script += uninstall.FinishScript(uninstall.Cascade)
		script += "if test -f /var/lib/lazgate/release-baselines/cascade.json; then \n" + provisioning.MigrationBaselineScript("cascade", "/var/lib/lazgate/release-baselines/cascade.json", "/usr/local/bin/lazgate-cascade-utils") + "fi\n"
	}
	_, err = s.runOperation(ctx, p, script)
	return err
}

var verifyMasqueTransport = `if test -L /etc/lazgate-cascade/masque0.conf &&
   { test -f "$masque_before" || systemctl is-active --quiet laz-masque; }; then
 effective=$(systemctl show -p ExecStart --value laz-masque)
 case "$effective" in *' --transport-socket-mark ` + fmt.Sprint(domain.TransportMark) + ` '*) ;; *) echo 'MASQUE transport socket mark not configured in systemd' >&2; exit 1 ;; esac
 for attempt in $(seq 1 20); do
  if curl -fsS --max-time 1 --output /dev/null http://127.0.0.1:9090/readyz 2>/dev/null; then break; fi
  if test "$attempt" = 20; then echo 'MASQUE transport listeners did not become ready; inspect SO_MARK startup diagnostics' >&2; exit 1; fi
  sleep 1
 done
 systemctl is-active --quiet laz-masque
 pid=$(systemctl show -p MainPID --value laz-masque)
 if ! tr '\000' '\n' < "/proc/$pid/cmdline" | awk -v mark=` + fmt.Sprint(domain.TransportMark) + ` '
   $0 == "--transport-socket-mark" && getline > 0 && $0 == mark { found=1 }
   END { exit !found }'; then
  echo 'Running MASQUE process lacks the required transport socket mark option' >&2
  exit 1
 fi
 journalctl --no-pager -o cat -u laz-masque "_PID=$pid" --grep 'transport SO_MARK verified' || true
fi
`
