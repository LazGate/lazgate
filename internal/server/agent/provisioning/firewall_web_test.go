package provisioning

import (
	"context"
	"fmt"
	"testing"

	"laz/internal/common/firewall"
	"laz/internal/common/managedweb"
)

func TestManagedWebActivationIncludesOnlyInstalledPanel(t *testing.T) {
	for _, test := range []struct {
		status string
		panel  bool
	}{{"loaded", true}, {"not-found", false}} {
		t.Run(test.status, func(t *testing.T) {
			run := func(_ context.Context, script string) (string, error) {
				switch script {
				case "LC_ALL=C ss -4 -H -ltnpe 'sport = :9443'":
					return "", nil
				case "LC_ALL=C ss -6 -H -ltnpe 'sport = :9443'":
					return "LISTEN 0 128 *:9443 *:* v6only:0", nil
				case managedweb.ProbeScript:
					return "managed", nil
				case "systemctl show lazgate.service --property=LoadState --value":
					return test.status, nil
				}
				return "", fmt.Errorf("unknown probe")
			}
			entries, err := InstalledWebFirewall(t.Context(), run, true)
			if err != nil {
				t.Fatal(err)
			}
			ports := map[firewall.Family]map[uint16]bool{firewall.IPv4: {}, firewall.IPv6: {}}
			for _, entry := range entries {
				if entry.Transport != firewall.TCP || entry.Direction != firewall.Incoming {
					t.Fatal(entry)
				}
				ports[entry.Family][entry.Port] = true
			}
			for _, family := range []firewall.Family{firewall.IPv4, firewall.IPv6} {
				if !ports[family][80] || !ports[family][443] || ports[family][9443] != test.panel {
					t.Fatal(ports)
				}
			}
		})
	}
}
