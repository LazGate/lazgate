package shoes

import (
	"context"
	"errors"
	"strings"

	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
)

// While a node is on maintenance, its DB row already contains the new target.
// Read only the served name, never the full YAML with its credentials.
const activeDomainScript = `python3 - <<'PY'
import yaml
with open('/etc/shoes/config.yaml') as source:
    names = [entry['domains'] for entry in yaml.safe_load(source)
             if entry.get('certificate_source') == 'public' and entry.get('type') == 'acme']
if len(names) != 1 or len(names[0]) != 1:
    raise SystemExit('unexpected Shoes certificate configuration')
print(names[0][0])
PY
`

func checkDeferredDomain(ctx context.Context, p operations.SettingsUpdate, run provisioning.RunCommand, host string) error {
	if p.Network != nil && p.Network.DDNS != nil {
		return nil
	}
	out, err := run(provisioning.ObservationContext(ctx), activeDomainScript)
	if err != nil {
		return err
	}
	current := strings.TrimSpace(out)
	if !util.PublicDomain(current) {
		return errors.New("invalid current Shoes domain")
	}
	if strings.EqualFold(current, p.Shoes.EndpointHost) {
		return nil
	}
	if p.TemporarySSHIP != "" {
		host = p.TemporarySSHIP
	}
	_, err = provisioning.CheckEndpointDomain(ctx, p.Shoes.EndpointHost, host, nil)
	return err
}
