package provisioning

import (
	"context"
	"fmt"
	"laz/internal/common/firewall"
	"laz/internal/common/hostfirewall"
	"laz/internal/common/managedweb"
	"strings"
)

// InstalledWebFirewall includes renewal listeners even when there is no
// challenge in progress and hence no process listening on the port.
func InstalledWebFirewall(ctx context.Context, run RunCommand, publicIPv6 bool) ([]firewall.Requirement, error) {
	raw, err := run(ObservationContext(ctx), managedweb.ProbeScript)
	if err != nil {
		return nil, err
	}
	shared, err := managedweb.ParseProbe(raw)
	if err != nil {
		return nil, err
	}
	families := []firewall.Family{firewall.IPv4}
	if publicIPv6 {
		families = append(families, firewall.IPv6)
	}
	var req []firewall.Requirement
	if shared {
		service, err := run(ObservationContext(ctx), "systemctl show lazgate.service --property=LoadState --value")
		if err != nil {
			return nil, err
		}
		status := strings.TrimSpace(service)
		if status != "loaded" && status != "not-found" {
			return nil, fmt.Errorf("unknown panel service state: %s", status)
		}
		for _, family := range families {
			req = append(req, firewall.ManagedCaddyListeners(family)...)
		}
		if status == "loaded" {
			grpc, err := hostfirewall.PanelListeners(ctx, run, publicIPv6, true)
			if err != nil {
				return nil, err
			}
			req = append(req, grpc...)
		}
		return req, nil
	}
	// These are Certbot's active renewal files; the lifecycle moves inactive
	// installations into separate directories that certbot renew does not scan.
	const renewal = `set -eu
for path in /etc/letsencrypt/renewal/lazgate-{profile}-*.conf; do
 if ! test -e "$path" && ! test -L "$path"; then continue; fi
 test -f "$path" && test ! -L "$path" && test "$(stat -c %u "$path")" = 0 && test -z "$(find "$path" -maxdepth 0 -perm /022 -print)"
 awk '/^\[renewalparams\]/{params=1; next} /^\[/{params=0} params && /^[[:space:]]*authenticator[[:space:]]*=/ {sub(/^[^=]*=[[:space:]]*/,""); sub(/[[:space:]]*$/,""); print; found++} END{if(found!=1)exit 1}' "$path"
done`
	for _, profile := range []string{"hysteria", "masque"} {
		methods, err := run(ObservationContext(ctx), strings.ReplaceAll(renewal, "{profile}", profile))
		if err != nil {
			return nil, fmt.Errorf("cannot inspect %s certificate renewal: %w", profile, err)
		}
		for _, method := range strings.Fields(methods) {
			if method != "standalone" {
				return nil, fmt.Errorf("unsupported %s renewal authenticator: %s", profile, method)
			}
			for _, family := range families {
				req = append(req, firewall.Requirement{Flow: firewall.Flow{Family: family, Direction: firewall.Incoming, Transport: firewall.TCP, Port: ACMEHTTPPort}, Component: profile, Reason: profile + " certificate renewal HTTP-01"})
			}
		}
	}
	return req, nil
}
