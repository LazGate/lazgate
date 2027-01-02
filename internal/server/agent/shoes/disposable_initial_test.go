package shoes

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"laz/internal/common/queue"
	"laz/internal/server/agent/operations"
)

// Keep the production YAML and service intact. The test service only changes
// the CA in its private runtime copy. Delay issuance using the native ACME
// retry state, without supplying any cached certificate.
const initialOrderFixture = `
cd /etc/shoes
install -m 644 /var/tmp/shoes-ca.pem ca.pem
curl --cacert ca.pem -fsS https://ca.example.org:15000/roots/0 >root.pem
cat >first.sh <<'SCRIPT'
set -eu
cd /etc/shoes
umask 077
sed -e 's@https://acme-v02.api.letsencrypt.org/directory@https://ca.example.org:14000/dir@' -e 's@/acme/production/@/acme/fixture/@' -e '/^  directory_url:/a\  ca_cert: /etc/shoes/ca.pem' config.yaml >/run/shoes/fixture.yaml
grep -Fq 'https://ca.example.org:14000/dir' /run/shoes/fixture.yaml
mkdir -p /var/lib/shoes/acme/fixture/test.example.org
cd /var/lib/shoes/acme/fixture/test.example.org
python3 - <<'PY'
import json,pathlib,subprocess,time
key=subprocess.check_output(['openssl','genpkey','-algorithm','EC','-pkeyopt','ec_paramgen_curve:prime256v1'],text=True)
with open('state.json','x') as out:
    json.dump(dict(account_key=key,domains=['test.example.org'],directory_url='https://ca.example.org:14000/dir',retry_at=int(time.time())+50),out)
PY
echo $$ >/run/shoes/initial.pid
exec /usr/local/bin/shoes --no-reload /run/shoes/fixture.yaml
SCRIPT
chmod 644 first.sh
mkdir -p /etc/systemd/system/shoes.service.d
printf '[Service]\nExecStart=\nExecStart=/bin/sh /etc/shoes/first.sh\n' >/etc/systemd/system/shoes.service.d/initial.conf
systemctl daemon-reload`

const initialOrderVerified = `
# Upgrade correctly rejects third-party drop-ins. Remove the fixture override
# without restarting the active process, then verify its original PID.
rm /etc/systemd/system/shoes.service.d/initial.conf
systemctl daemon-reload
test "$(systemctl show -p MainPID --value shoes)" = "$(cat /run/shoes/initial.pid)"
curl -fsS --unix-socket /run/shoes/management.sock http://localhost/health
install -d -m 700 /var/lib/shoes/acme/production/test.example.org
cp /etc/shoes/root.pem /var/lib/shoes/acme/production/test.example.org/test.crt
`

// Shorten only the first attempt, preserving the worker, journal, real
// 15-second polling interval and the full deadline on explicit continuation.
type firstOrderHandler struct {
	installer *Installer
	first     int64
	calls     int
}

func (h *firstOrderHandler) Handle(ctx context.Context, m queue.Message) (operations.Result, error) {
	var s installState
	if err := json.Unmarshal(m.Payload, &s); err != nil {
		return operations.Result{}, err
	}
	now := time.Now()
	remaining := time.Until(time.UnixMilli(s.Deadline))
	switch h.calls {
	case 0:
		if remaining < 14*time.Minute || remaining > 15*time.Minute {
			return operations.Result{}, fmt.Errorf("initial deadline %s", remaining)
		}
		h.first = now.Add(14 * time.Second).UnixMilli()
		s.Deadline = h.first
		m.Payload, _ = json.Marshal(s)
	case 1:
		if s.Deadline != h.first || remaining > 0 {
			return operations.Result{}, fmt.Errorf("redelivery changed the deadline")
		}
	case 2:
		if remaining < 14*time.Minute || remaining > 15*time.Minute {
			return operations.Result{}, fmt.Errorf("continued deadline %s", remaining)
		}
	}
	h.calls++
	result, err := h.installer.Handle(ctx, m)
	if h.calls == 1 && (len(result.Next) != 1 || result.Next[0].Type != m.Type || result.Next[0].AvailableAt.Before(now.Add(15*time.Second))) {
		return operations.Result{}, fmt.Errorf("expected delayed certificate poll")
	}
	return result, err
}
