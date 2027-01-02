package shoes

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"testing"

	"laz/internal/common/firewall"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
)

func TestDeferredListeners(t *testing.T) {
	id := util.New()
	web := map[netip.AddrPort]bool{netip.MustParseAddrPort("192.0.2.1:8443"): true}
	keep := append(provisioning.SettingsUFWPortFlows(firewall.UDP, 24443), provisioning.SettingsUFWPortFlows(firewall.TCP, 80)...)
	bound, _, err := provisioning.BoundUFWListenerFlow("192.0.2.1", firewall.TCP, 8443)
	if err != nil {
		t.Fatal(err)
	}
	keep = append(keep, bound)
	obsolete := append(provisioning.SettingsUFWPortFlows(firewall.UDP, 443), provisioning.SettingsUFWPortFlows(firewall.TCP, 443)...)
	raw, err := json.Marshal(append(keep, obsolete...))
	if err != nil {
		t.Fatal(err)
	}
	inventory := func(s string) provisioning.RunCommand {
		return func(context.Context, string) (string, error) { return "LAZGATE_SHOES_LISTENERS " + s + "\n", nil }
	}
	got, err := obsoleteListeners(t.Context(), inventory(string(raw)), id, 24443, web)
	if err != nil || !slices.Equal(got, obsolete) {
		t.Fatalf("retire %v: %v", got, err)
	}
	for _, bad := range []string{"", "null", "[{}]", `[{"direction":"routed","family":4,"transport":"udp","port":443}]`} {
		if _, err := obsoleteListeners(t.Context(), inventory(bad), id, 24443, web); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
