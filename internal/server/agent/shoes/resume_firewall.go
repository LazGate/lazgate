package shoes

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"

	"laz/internal/common/firewall"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
)

// Multiple saves during maintenance replace the desired configuration. Only
// the host knows which rules this installation actually owns at resume time.
func obsoleteListeners(ctx context.Context, run provisioning.RunCommand, id util.UUID, port int, web map[netip.AddrPort]bool) ([]firewall.Flow, error) {
	path, err := uninstall.ProcedureVersion.Path(uninstall.Shoes)
	if err != nil {
		return nil, err
	}
	out, err := run(ctx, "/bin/sh "+util.ShellQuote(path)+" ufw-list-listeners "+id.String()+"\n")
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	payload, ok := strings.CutPrefix(lines[len(lines)-1], "LAZGATE_SHOES_LISTENERS ")
	var records []firewall.Flow
	if !ok || json.Unmarshal([]byte(payload), &records) != nil || records == nil {
		return nil, errors.New("invalid Shoes firewall inventory")
	}
	keep := map[firewall.Flow]bool{}
	add := func(proto firewall.Transport, port int) {
		for _, flow := range provisioning.SettingsUFWPortFlows(proto, port) {
			keep[flow] = true
		}
	}
	add(firewall.UDP, port)
	add(firewall.TCP, 80) // ACME HTTP-01 remains required in all website modes.
	for addr := range web {
		if !addr.Addr().IsValid() {
			add(firewall.TCP, int(addr.Port()))
			continue
		}
		flow, needed, e := provisioning.BoundUFWListenerFlow(addr.Addr().String(), firewall.TCP, int(addr.Port()))
		if e != nil {
			return nil, e
		}
		if needed {
			keep[flow] = true
		}
	}
	var retire []firewall.Flow
	for _, f := range records {
		if f.Direction != firewall.Incoming || f.Port == 0 || (f.Transport != firewall.TCP && f.Transport != firewall.UDP) || (f.Family != firewall.IPv4 && f.Family != firewall.IPv6) || f.Input != "" || f.Output != "" || f.Source.IsValid() {
			return nil, errors.New("unexpected Shoes firewall scope")
		}
		if !keep[f] {
			retire = append(retire, f)
		}
	}
	return retire, nil
}
