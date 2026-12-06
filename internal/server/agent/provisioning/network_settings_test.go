package provisioning

import (
	"laz/internal/common/util"
	"laz/internal/server/common/ddns"
	"testing"
)

func TestRefreshInstallationDDNSDistinguishesSelectionFromResolution(t *testing.T) {
	original := ddns.Installation{EntryID: util.New(), Subdomain: "vpn", IPMode: "both", IPv4: "auto", IPv6: "auto"}
	for _, tc := range []struct {
		name   string
		change func(*ddns.Installation)
		reset  bool
	}{
		{"unchanged", func(*ddns.Installation) {}, false},
		{"provider", func(v *ddns.Installation) { v.EntryID = util.New() }, true},
		{"hostname", func(v *ddns.Installation) { v.Subdomain = "other" }, true},
		{"family", func(v *ddns.Installation) { v.IPMode = "v4" }, true},
		{"IPv4", func(v *ddns.Installation) { v.IPv4 = "1.1.1.1" }, true},
		{"IPv6", func(v *ddns.Installation) { v.IPv6 = "2606:4700:4700::1111" }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			selection, resolved, current := original, original, original
			resolved.IPv4, resolved.IPv6 = "8.8.8.8", "2001:4860:4860::8888"
			resolved.PlanID = util.New()
			selection.PlanID = resolved.PlanID
			choice, addresses := &selection, &resolved
			tc.change(&current)
			RefreshInstallationDDNS(&addresses, &choice, &current)
			if tc.reset {
				if addresses.IPv4 != current.IPv4 || addresses.IPv6 != current.IPv6 || choice.EntryID != current.EntryID || !addresses.PlanID.IsZero() {
					t.Fatal("stale selection or evidence retained")
				}
			} else if addresses.IPv4 != "8.8.8.8" || addresses.IPv6 != "2001:4860:4860::8888" || addresses.PlanID != resolved.PlanID {
				t.Fatal("resolution or operation evidence lost")
			}
			addresses.IPv4 = "9.9.9.9"
			if choice.IPv4 != current.IPv4 || current.IPv4 == "9.9.9.9" {
				t.Fatal("selection aliases resolved addresses")
			}
			RefreshInstallationDDNS(&addresses, &choice, nil)
			if addresses != nil || choice != nil {
				t.Fatal("disabled DDNS retained")
			}
		})
	}
}
