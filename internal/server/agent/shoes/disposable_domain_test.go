package shoes

import (
	"context"
	"os"
	"testing"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/preflight"
)

// Only the isolated fixture redirects new orders to Pebble. The persisted
// configuration and the agent's backup remain byte-for-byte production YAML.
func checkDomainChange(t *testing.T, ctx context.Context, h SettingsOperation, node util.UUID, docker func(string, string) string) {
	t.Helper()
	docker("", `cd /etc/shoes
install -m 644 /var/tmp/shoes-ca.pem ca.pem
curl --cacert ca.pem -fsS https://ca.example.org:15000/roots/0 >root.pem
cat >fixture.sh <<'SH'
set -eu
cd /etc/shoes
if grep -Fq 'test.example.org' config.yaml; then
 exec /usr/local/bin/shoes --no-reload /etc/shoes/config.yaml
fi
umask 077
sed -e 's@https://acme-v02.api.letsencrypt.org/directory@https://ca.example.org:14000/dir@' -e 's@/acme/production/@/acme/fixture/@' -e '/^  directory_url:/a\  ca_cert: /etc/shoes/ca.pem' config.yaml >/run/shoes/fixture.yaml
grep -Fq 'https://ca.example.org:14000/dir' /run/shoes/fixture.yaml
exec /usr/local/bin/shoes --no-reload /run/shoes/fixture.yaml
SH
chmod 644 fixture.sh
mkdir -p /etc/systemd/system/shoes.service.d
cat >/etc/systemd/system/shoes.service.d/ca.conf <<'UNIT'
[Service]
ExecStart=
ExecStart=/bin/sh /etc/shoes/fixture.sh
UNIT
systemctl daemon-reload`)
	const resources = `sha256sum /etc/shoes/config.yaml /var/lib/shoes/acme/production/test.example.org/state.json
stat -c '%U:%G:%a' /etc/shoes/config.yaml /var/lib/shoes/acme/production/test.example.org/state.json`
	before := docker("", resources)
	original, e := h.Store.GetHysteria2NodeConfig(node)
	if e != nil {
		t.Fatal(e)
	}
	edit := func(name string) operations.SettingsUpdate {
		c := original
		c.EndpointHost = name
		c.UpdatedAt = time.Now().UTC()
		c.ConfigVersionMS = max(c.ConfigVersionMS+1, c.UpdatedAt.UnixMilli())
		return operations.SettingsUpdate{OperationID: util.New(), NodeID: node, PreviousShoes: &original, Shoes: &c}
	}
	pre := preflight.Service{Store: h.Store.(preflight.Store), LookupHost: func(_ context.Context, name string) ([]string, error) {
		if name == "wrong.example.org" {
			return []string{"192.0.2.23"}, nil
		}
		return []string{"127.0.0.1"}, nil
	}}
	wrong := pre.Execute(ctx, edit("wrong.example.org"))
	rejected := false
	for _, c := range wrong.Checks {
		if c.ID == "domain" && c.Status == "error" {
			rejected = true
		}
	}
	if wrong.OK || !rejected || docker("", resources) != before {
		t.Fatal("mismatched domain not rejected before apply")
	}
	t.Log("wrong DNS rejected before changing the host")
	// The long scenario only observes 503 and lets the agent reach its own deadline.
	full := os.Getenv("SHOES_DOMAIN_TIMEOUT") == "1"
	if full {
		docker("", "touch /run/wait-for-deadline")
	}
	docker("", `cat >/run/stop-unready.sh <<'SH'
set -eu
for i in $(seq 1 60);do
 if test -s /var/lib/shoes/acme/fixture/refused.example.org/state.json;then
  sleep 5
  code=$(curl -sS -o /dev/null -w '%{http_code}' --unix-socket /run/shoes/management.sock http://localhost/health)
  test "$code" = 503
  touch /run/observed-503
  if ! test -f /run/wait-for-deadline; then systemctl stop shoes;fi
  exit
 fi
 sleep 1
done
exit 1
SH
systemd-run --unit=stop-unready /bin/sh /run/stop-unready.sh`)
	bad := edit("refused.example.org")
	start := time.Now()
	t.Log("starting rejected ACME order", start.UTC())
	if reason, err := h.Apply(ctx, util.New(), bad, false); err != nil || reason == "" {
		t.Fatal("expected confirmed rollback", reason, err)
	}
	elapsed := time.Since(start)
	t.Log("rejected domain apply and rollback took", elapsed)
	if full && (elapsed < 15*time.Minute || elapsed >= 17*time.Minute) {
		t.Fatal("unexpected time to restore service", elapsed)
	}
	docker("", `test -f /run/observed-503
test ! -e /etc/shoes/config.yaml.lazgate-settings-previous
curl -fsS --cacert /var/lib/shoes/acme/production/test.example.org/test.crt --resolve test.example.org:443:127.0.0.1 https://test.example.org/
/var/tmp/go-client speedtest -c /var/tmp/go.yaml --data-size 131072 --disable-update-check >/run/old-domain.log 2>&1
grep 'upload test complete' /run/old-domain.log
grep 'download test complete' /run/old-domain.log`)
	saved, e := h.Store.GetHysteria2NodeConfig(node)
	if e != nil || saved.EndpointHost != original.EndpointHost || saved.ConfigVersionMS != original.ConfigVersionMS || docker("", resources) != before {
		t.Fatal("old resources not restored", e)
	}
	t.Log("unready domain restored, original certificate and Go profile verified")
	good := edit("next.example.org")
	if report := pre.Execute(ctx, good); !report.OK {
		t.Fatal(report.Failure())
	}
	if why, e := h.Apply(ctx, util.New(), good, false); e != nil || why != "" {
		t.Fatal("new domain", why, e)
	}
	if why, e := h.Publish(good); e != nil || why != "" {
		t.Fatal("publish new domain", why, e)
	}
	current, e := h.Store.GetHysteria2NodeConfig(node)
	if e != nil || current.EndpointHost != "next.example.org" || current.AppliedConfigVersionMS != good.Shoes.ConfigVersionMS {
		t.Fatal("wrong published domain or revision", e)
	}
	docker("", `umask 077
curl --cacert /etc/shoes/root.pem --resolve next.example.org:443:127.0.0.1 -fsS https://next.example.org/
python3 - <<'PY'
import json
c=json.load(open('/var/tmp/go.yaml'))
c['tls']=dict(sni='next.example.org',ca='/etc/shoes/root.pem')
with open('/run/new.yaml','w') as f:json.dump(c,f)
PY
/var/tmp/go-client speedtest -c /run/new.yaml --data-size 131072 --disable-update-check >/run/new-domain.log 2>&1
grep 'upload test complete' /run/new-domain.log
grep 'download test complete' /run/new-domain.log
test -s /var/lib/shoes/acme/production/test.example.org/state.json
test -s /var/lib/shoes/acme/fixture/next.example.org/state.json`)
	t.Log("domain changed through the agent, HTTPS and QUIC verified")
}
