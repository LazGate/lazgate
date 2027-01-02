#!/bin/bash
# Runs only against a fresh disposable systemd container. Requires Docker Desktop
# with host.docker.internal forwarding and a Go toolchain on the host.
set -euo pipefail
cd "$(dirname "$0")/../../.."
: "${SHOES_INSTALL_ASSETS:?absolute path to the directory containing fork/ and agent/}"
: "${SHOES_GO_CLIENT:?absolute path to the stock Linux Go client}"
if [[ ${SHOES_OTHER_VPNS:-0} == 1 && ${SHOES_COEXIST:-0} != 1 ]]; then
 echo "SHOES_OTHER_VPNS requires SHOES_COEXIST=1" >&2
 exit 2
fi
if [[ ${SHOES_DOMAIN_TIMEOUT:-0} == 1 ]]; then export SHOES_DOMAIN=1;fi
if [[ ${SHOES_TEST_GEO:-0} == 1 ]]; then export SHOES_TEST_ROUTES=1;fi
if [[ ${SHOES_PANEL_METER:-0} == 1 ]]; then export SHOES_PANEL=1;fi
modes=0
for mode in "${SHOES_TEST_GEO:-0}" "${SHOES_FIRST_ACME:-0}" "${SHOES_PANEL:-0}" "${SHOES_DOMAIN:-0}" "${SHOES_DEFERRED:-0}" "${SHOES_TEST_PAIR:-0}" "${SHOES_REINSTALL:-0}" "${SHOES_COEXIST:-0}"; do
 if [[ "$mode" == 1 ]]; then modes=$((modes+1)); fi
done
if ((modes > 1)); then
 echo "Run the panel, domain, deferred, pair, reinstall and coexistence scenarios separately" >&2
 exit 2
fi
image=${SHOES_INSTALL_IMAGE:-lazgate-dev-shoes-install-target:latest}
if ! docker image inspect "$image" >/dev/null 2>&1;then
 docker image inspect lazgate-dev-masque-install-target:latest >/dev/null 2>&1 || docker build -t lazgate-dev-masque-install-target:latest deploy/dev/masque
 docker build -t "$image" deploy/dev/shoes
fi
new_host() {
docker run -d --privileged --cgroupns=private --tmpfs /run --tmpfs /tmp:noexec -p 127.0.0.1::22 --entrypoint /bin/sh "$image" -ec '
 ln -sf /dev/null /etc/systemd/system/systemd-binfmt.service
 ln -sf /dev/null /etc/systemd/system/proc-sys-fs-binfmt_misc.automount
 exec /lib/systemd/systemd'
}
f=$(new_host)
d=$(mktemp -d)
cleanup() {
 if test -s "$d/exit.id";then docker rm -fv "$(cat "$d/exit.id")" >/dev/null || true;fi
 if test -s "$d/ca.id";then docker rm -fv "$(cat "$d/ca.id")" >/dev/null || true;fi
 if test -s "$d/web.id";then docker rm -v "$(cat "$d/web.id")" >/dev/null || true;fi
 docker rm -fv "$f" >/dev/null || true
 if test -s "$d/ca-net.id";then docker network rm "$(cat "$d/ca-net.id")" >/dev/null || true;fi
 rm -rf -- "$d"
}
trap cleanup EXIT
prepare_host() {
local f=$1
for _ in {1..30}; do
 if docker exec "$f" systemctl is-active --quiet ssh;then break;fi
 sleep 1
done
docker exec "$f" sh -ec '
 test "$(cat /proc/1/comm)" = systemd
 test "$(systemctl is-enabled systemd-binfmt.service || :)" = masked
 systemctl is-active --quiet ssh
 touch /run/shoes-disposable-fixture
 ip -6 addr add 2001:db8:1::1/128 dev lo
 ufw allow 22/tcp
 ufw allow 51820/udp comment neighbor
 ufw --force enable
 ufw status | grep neighbor >/run/neighbor.rules
 systemd-run --unit=neighbor /usr/bin/python3 -m http.server 51820 --bind 127.0.0.1 --directory /var/empty
 systemctl show -p MainPID --value neighbor >/run/neighbor.pid'
}
prepare_host "$f"
unset SHOES_EXIT_FIXTURE
if [[ ${SHOES_TEST_PAIR:-0} == 1 ]]; then
 new_host >"$d/exit.id"
 SHOES_EXIT_FIXTURE=$(cat "$d/exit.id")
 export SHOES_EXIT_FIXTURE
 prepare_host "$SHOES_EXIT_FIXTURE"
 net=shoes-pair-${f:0:8}
 docker network create --internal "$net" >"$d/ca-net.id"
 docker network connect "$net" "$f"
 docker network connect "$net" "$SHOES_EXIT_FIXTURE"
 ip=$(docker inspect -f "{{(index .NetworkSettings.Networks \"$net\").IPAddress}}" "$SHOES_EXIT_FIXTURE")
 [[ "$ip" =~ ^[0-9.]+$ ]]
 docker exec "$f" sh -ec 'echo "$1 exit.example.org" >> /etc/hosts' sh "$ip"
 for host in "$f" "$SHOES_EXIT_FIXTURE"; do
  docker cp deploy/dev/shoes/pair.py "$host":/var/tmp/pair.py
  docker exec "$host" sh -ec 'ip addr add 192.0.2.41/32 dev lo; ip addr add 192.0.2.42/32 dev lo'
 done
 docker exec "$f" systemd-run --unit=entry-test /usr/bin/python3 /var/tmp/pair.py serve entry
 docker exec "$SHOES_EXIT_FIXTURE" systemd-run --unit=exit-test /usr/bin/python3 /var/tmp/pair.py serve exit
fi
if [[ ${SHOES_COEXIST:-0} == 1 ]]; then
 docker cp "$SHOES_GO_CLIENT" "$f":/usr/local/bin/hysteria
 docker exec "$f" chmod 755 /usr/local/bin/hysteria
 docker exec -i "$f" bash <deploy/dev/shoes/neighbor.sh
 if [[ ${SHOES_OTHER_VPNS:-0} == 1 ]]; then
  copy_tools() {
   local source=$1
   shift
   docker run --rm --network none --entrypoint tar "$source" -C /usr/local/bin -cf - "$@" |
    docker exec -i "$f" tar -C /usr/local/bin -xf -
  }
  copy_tools "${SHOES_AWG_IMAGE:-lazgate-dev-review-amnezia:latest}" awg amneziawg-go
  copy_tools "${SHOES_MASQUE_IMAGE:-lazgate-dev-review-masque:latest}" laz-masque-server laz-masque-probe
  docker exec -i "$f" sh -ec "cat >/run/neighbors.py" <deploy/dev/shoes/neighbors.py
  docker exec -i "$f" sh -ec "cat >/run/neighbors.sh" <deploy/dev/shoes/neighbors.sh
  docker exec "$f" bash /run/neighbors.sh start
 fi
 for file in network.py systemd_fixture.py;do
   docker exec -i "$f" sh -ec 'cat >"/run/$1"; test -s "/run/$1"' sh "$file" <"internal/server/agent/linuxsettings/$file"
 done
fi
if [[ ${SHOES_TEST_ROUTES:-0} == 1 ]]; then
 docker exec -i "$f" sh -es <<'SH'
test -f /run/shoes-disposable-fixture
ip addr add 192.0.2.41/32 dev lo
ip addr add 192.0.2.42/32 dev lo
printf '192.0.2.41 multiple.example.org\n192.0.2.42 multiple.example.org\n127.0.0.1 private.example.org\n' >> /etc/hosts
SH
 docker cp deploy/dev/shoes/routes.py "$f":/var/tmp/routes.py
fi
start_ca() {
n=shoes-ca-${f:0:8}
docker network create --internal "$n" >"$d/ca-net.id"
docker network connect --alias test.example.org --alias next.example.org "$n" "$f"
tls=$(mktemp -d "$d/ca.XXXXXX")
echo "$tls" >"$d/ca-dir"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 2 -subj /CN=ca.example.org -addext subjectAltName=DNS:ca.example.org -addext basicConstraints=critical,CA:FALSE -keyout "$tls/key.pem" -out "$tls/cert.pem"
chmod 644 "$tls/key.pem"
sed 's@test/certs/localhost/@/config/@g' deploy/dev/masque/pebble.json >"$tls/pebble.json"
docker exec -i "$f" sh -ec "cat >/var/tmp/shoes-ca.pem; chmod 644 /var/tmp/shoes-ca.pem" <"$tls/cert.pem"
img=$(awk '/image: .*pebble/{print $2}' deploy/dev/masque/compose.yml)
docker run -d --network "$n" --network-alias ca.example.org --network-alias refused.example.org -v "$tls:/config:ro" -e PEBBLE_VA_NOSLEEP=1 -e PEBBLE_WFE_NONCEREJECT=0 "$img" -config /config/pebble.json >"$d/ca.id"
sleep 2
}
if [[ ${SHOES_DOMAIN:-0} == 1 || ${SHOES_FIRST_ACME:-0} == 1 ]]; then start_ca; fi
export SHOES_INSTALL_FIXTURE="$f"
if [[ ${SHOES_PANEL:-0} == 1 ]]; then
 if [[ ${SHOES_PANEL_METER:-0} != 1 ]]; then : "${SHOES_NEXT_BUILD:?path to the alternate Shoes build}"; fi
 go test ./internal/server -timeout=12m -count=1 -run '^TestDisposableShoesPanel$' -v
 exit 0
fi
go test ./internal/server/agent/shoes -timeout=25m -count=1 -run '^TestDisposableInstall$' -v
if [[ ${SHOES_FIRST_ACME:-0} == 1 ]]; then
 docker logs "$(cat "$d/ca.id")" >"$d/ca.log" 2>&1
 test "$(grep -Fc 'Added order "' "$d/ca.log")" = 1
 grep -Fq 'set VALID by completed challenge' "$d/ca.log"
 echo "One ACME order verified across continuation"
 exit 0
fi
if [[ ${SHOES_DOMAIN:-0} == 1 ]]; then
 docker logs "$(cat "$d/ca.id")" >"$d/ca.log" 2>&1
 grep -F 'refused.example.org' "$d/ca.log" >/dev/null
 grep -F 'set INVALID by invalid authz' "$d/ca.log" >/dev/null
 grep -F 'next.example.org' "$d/ca.log" >/dev/null
 exit 0
fi
if [[ ${SHOES_TEST_GEO:-0} == 1 || ${SHOES_DEFERRED:-0} == 1 || ${SHOES_TEST_PAIR:-0} == 1 || ${SHOES_REINSTALL:-0} == 1 ]];then exit 0;fi

docker exec -i "$f" bash -es <<'SH'
set -o pipefail
ufw status | grep neighbor | cmp - /run/neighbor.rules
systemctl is-active --quiet neighbor
systemctl show -p MainPID --value neighbor | cmp - /run/neighbor.pid
if test -s /run/hy2.pid; then
 if test -f /run/neighbors.sh; then bash /run/neighbors.sh verify; fi
 ufw status | grep hysteria | cmp - /run/hy2.rules
 systemctl show -p MainPID --value hysteria-server hy2-client hy2-stream | cmp - /run/hy2.pid
 sha256sum --check /run/hy2.sha256
 before=$(cat /run/seq)
 sleep 1
 test "$(cat /run/seq)" -gt "$before"
 echo "Hysteria survived Shoes removal, uninterrupted stream replies $(cat /run/seq)"
 if ufw status | grep -Eq '^(443/(udp|tcp)|80/tcp) '; then exit 1;fi
 exit 0
fi
ufw status
for rule in 80/tcp 443/tcp 443/udp; do
 ufw status | grep "^$rule " | grep -v "(v6)" | grep -q ALLOW
 ufw status | grep "^$rule (v6)" | grep -q ALLOW
done
SH

if [[ ${SHOES_COEXIST:-0} == 1 ]];then exit 0;fi

# Only the disposable fixture overrides the public CA. Retain the original
# rendered YAML for the rollback check and use independent TLS issuers.
start_ca
docker exec "$f" cp /var/tmp/shoes-ca.pem /etc/shoes/ca.pem
docker exec -i "$f" sh -es <<'SH'
test -f /run/shoes-disposable-fixture
cd /etc/shoes
curl --cacert ca.pem -fsS https://ca.example.org:15000/roots/0 >root.pem
if ! test -f original.yaml;then cp -p config.yaml original.yaml;fi
sed -e 's@https://acme-v02.api.letsencrypt.org/directory@https://ca.example.org:14000/dir@' -e 's@/acme/production/@/acme/fixture/@' -e '/^  directory_url:/a\  ca_cert: /etc/shoes/ca.pem' original.yaml >config.yaml
systemctl restart shoes
for i in $(seq 1 32);do
 if curl --unix-socket /run/shoes/management.sock -fsS http://localhost/health >/dev/null 2>&1;then break;fi
 sleep 1
done
curl --unix-socket /run/shoes/management.sock -fsS http://localhost/stats
for addr in 127.0.0.1 '[::1]'; do
 test "$(curl --cacert root.pem --resolve "test.example.org:443:$addr" -fsS https://test.example.org/)" = second
 test "$(curl --resolve "test.example.org:80:$addr" -sS -o /dev/null -w '%{http_code}' http://test.example.org/.well-known/acme-challenge/unknown)" = 404
done
SH
docker exec "$f" test -f /run/shoes-disposable-fixture
docker exec -i "$f" python3 - <deploy/dev/shoes/renew.py
LAZ_SHOES_CADDY_FIXTURE="$d" go test ./internal/common/managedweb -count=1 -run TestExportShoesCaddyFixture
c=$(docker create --network none caddy:2.11.9-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0)
echo "$c" >"$d/web.id"
docker cp "$c":/usr/bin/caddy "$d/caddy"
docker rm -v "$c"
rm "$d/web.id"
docker exec "$f" sh -ec 'mkdir -p /opt/lazgate/bin /opt/lazgate/caddy-sites;systemctl stop shoes'
docker cp "$d/caddy" "$f":/opt/lazgate/bin/caddy
docker cp "$d/root.caddy" "$f":/opt/lazgate/Caddyfile
docker cp "$d/shoes-web.sh" "$f":/var/tmp/shoes-web.sh
docker exec -i "$f" sh -es <<'SH'
id lazgate-caddy >/dev/null 2>&1 || useradd --system --create-home -d /var/lib/lazgate-caddy lazgate-caddy
cd /opt/lazgate
echo native-v1 >.lazgate-installation
chown root:root bin/caddy Caddyfile
chmod 755 bin/caddy
cat >/etc/systemd/system/lazgate-caddy.service <<'UNIT'
[Service]
User=lazgate-caddy
AmbientCapabilities=CAP_NET_BIND_SERVICE
ExecStart=/opt/lazgate/bin/caddy run --config /opt/lazgate/Caddyfile --adapter caddyfile
ExecReload=/opt/lazgate/bin/caddy reload --config /opt/lazgate/Caddyfile --adapter caddyfile
UNIT
systemctl daemon-reload
systemctl start lazgate-caddy
sleep 1
sh /var/tmp/shoes-web.sh
cd /etc/shoes
if ! test -f standalone.yaml;then cp -p config.yaml standalone.yaml;fi
sed -e 's@test.example.org@next.example.org@g' -e 's@\[::\]:80@127.0.0.1:28267@g' -e '/listen_https:/d' -e '/force_https:/d' standalone.yaml >config.yaml
systemctl start shoes
for i in $(seq 1 36);do
 if curl --unix-socket /run/shoes/management.sock -fsS http://localhost/health >/dev/null 2>&1;then break;fi
 sleep 1
done
curl --unix-socket /run/shoes/management.sock -fsS http://localhost/health
curl --unix-socket /run/shoes/management.sock -fsS http://localhost/stats
curl --cacert /var/lib/lazgate-caddy/.local/share/caddy/pki/authorities/local/root.crt --resolve next.example.org:443:127.0.0.1 -fsS https://next.example.org/
python3 -c 'import json;print(json.load(open("/var/lib/shoes/acme/fixture/next.example.org/state.json"))["certificate"])' > /var/tmp/chain.pem
openssl x509 -in /var/tmp/chain.pem -noout -subject -issuer
openssl verify -CAfile root.pem -untrusted /var/tmp/chain.pem -verify_hostname next.example.org /var/tmp/chain.pem
SH
docker exec -i "$f" sh -es <<'SH'
test -f /run/shoes-disposable-fixture
umask 077
cd /var/tmp
python3 - <<'PY'
import sqlite3,json,uuid
with sqlite3.connect("file:/var/lib/lazgate-shoes-agent/state.db?mode=ro",uri=True) as db:
 uid,=db.execute('select native_auth_id from auth_users').fetchone()
uid=str(uuid.UUID(uid))
cfg=dict(server='127.0.0.1:443',auth=uid+':secret',tls=dict(sni='next.example.org',ca='/etc/shoes/root.pem'),obfs=dict(type='salamander',salamander=dict(password='test-transport')))
open('client.yml','w').write(json.dumps(cfg))
PY
./go-client speedtest -c client.yml --data-size 131072 --disable-update-check >client.log 2>&1 || { tail -5 client.log;exit 1; }
grep 'test complete' client.log
curl --unix-socket /run/shoes/management.sock -fsS http://localhost/stats|python3 -c 'import json,sys;r=json.load(sys.stdin);assert len(r["users"])==1 and r["users"][0]["tx"]==r["users"][0]["rx"]==131072;print("Counters OK")'
SH

docker exec "$f" sh -ec '
 systemctl stop lazgate-caddy
 cd /etc/shoes
 cp -p standalone.yaml config.yaml
 systemctl restart shoes
 curl --retry 8 --retry-all-errors --retry-delay 1 -fsS --cacert root.pem --resolve test.example.org:443:127.0.0.1 https://test.example.org/
'
