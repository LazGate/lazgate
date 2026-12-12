#!/bin/bash
set -euo pipefail
d=$(mktemp -d)
image=${LAZGATE_UFW_SYSTEMD_TEST_IMAGE:?set a disposable systemd image with sshd}
c=$(docker run --rm -d --privileged --cgroupns=private --tmpfs /run --tmpfs /run/lock -p 127.0.0.1::22 --entrypoint /sbin/init "$image")
cleanup(){ docker stop "$c" >/dev/null; rm -rf "$d"; }
trap cleanup EXIT
arch=$(docker image inspect --format '{{.Architecture}}' "$image")
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -ldflags="-X main.version=v0.0.1" -o "$d/installer" ./cmd/lazgate-installer
docker exec "$c" sh -ec 'systemctl is-system-running --wait || :; apt-get update -qq; apt-get install -y -qq python3; install -d -m700 /var/lib/lazgate-installer; ssh-keygen -A; systemctl reset-failed ssh.service; systemctl start ssh'
chmod 700 "$d/installer"
docker cp "$d/installer" "$c:/var/lib/lazgate-installer/lazgate-installer"
docker cp internal/installer/. "$c:/root/fixture-assets"
docker exec "$c" chown -R root:root /var/lib/lazgate-installer/lazgate-installer /root/fixture-assets
ssh-keygen -q -t ed25519 -N '' -f "$d/probe"
port=$(docker port "$c" 22/tcp | cut -d: -f2)
pub=$(cut -d' ' -f1,2 "$d/probe.pub")
ssh-keygen -q -t ed25519 -N '' -f "$d/bootstrap"
docker exec -i "$c" sh -ec 'umask 077; mkdir -p /root/.ssh; cat > /root/.ssh/authorized_keys' <"$d/bootstrap.pub"
key=$(docker exec "$c" cat /etc/ssh/ssh_host_ed25519_key.pub)
printf '[127.0.0.1]:%s %s\n' "$port" "$key" >"$d/known"
peer=$(ssh -F /dev/null -o StrictHostKeyChecking=yes -o UserKnownHostsFile="$d/known" -o BatchMode=yes -o IdentitiesOnly=yes -i "$d/bootstrap" -p "$port" root@127.0.0.1 'echo "$SSH_CONNECTION"')
if [[ -n ${LAZGATE_HYSTERIA_PROBE_IMAGE:-} ]]; then
 src=$(docker create "$LAZGATE_HYSTERIA_PROBE_IMAGE")
 docker cp "$src:/usr/local/bin/hysteria" "$d/hysteria"
 docker rm "$src" >/dev/null
 docker cp "$d/hysteria" "$c:/usr/local/bin/hysteria"
 docker exec -i "$c" bash -se <<'VPN'
umask 077
mkdir -p /etc/hysteria /etc/lazgate-probes
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=vpn.test -addext subjectAltName=DNS:vpn.test -keyout /root/vpn-key -out /root/vpn-cert 2>/dev/null
cat >/etc/hysteria/config.yaml <<'YAML'
listen: 0.0.0.0:24445
disableUDP: true
tls: {cert: /root/vpn-cert, key: /root/vpn-key}
auth: {type: password, password: fixture}
YAML
echo '{"server":"127.0.0.1:24445","auth":"fixture","tls":{"sni":"vpn.test","ca":"/root/vpn-cert"}}' >/etc/lazgate-probes/hysteria.json
cd /root/fixture-assets
python3 - <<'OWNER'
from ufw_activation import life
import uuid
identity=str(uuid.uuid4())
with life.locked():
    life.save(dict(schema=1,components={'hysteria':dict(origin='lazgate',phase='installed',versions={},installation_id=identity)}))
    life.atomic(life.OWNERS+'/lazgate-hysteria-agent',identity.encode())
OWNER
systemd-run --unit=hysteria-server /usr/local/bin/hysteria server -c /etc/hysteria/config.yaml
for _ in {1..30}; do ss -lun | grep -q ':24445 ' && exit 0; sleep .2; done
exit 1
VPN
fi
docker exec "$c" sh -c 'echo "{\"version\":\"v0.0.1\"}" >/root/fixture-assets/release.json'
docker exec -i -w /root/fixture-assets "$c" python3 - "$peer" >"$d/absent-plan" <<'PREVIEW'
from runner import Operation, atomic, ufw_review
import json,sys,tempfile
with tempfile.TemporaryDirectory() as directory:
    op=Operation(directory)
    try:
        atomic(op.directory/'launcher.json',dict(connection=sys.argv[1]))
        preview=op.prepare(dict(domain='panel.test',enable_ufw=True))
        assert not preview['fields'] and all(row['level']=='ok' for row in preview['checks']),preview['checks']
        check=next(row for row in preview['checks'] if row['name']=='UFW')
        assert check['mode']=='absent' and preview['ufw_review']==ufw_review(check)
        op.confirm(preview['config'],preview['ufw_review'])
        print(json.dumps(op.state['ufw_selection']['plan']))
    finally:
        op.close()
PREVIEW
if [[ -n ${LAZGATE_HYSTERIA_PROBE_IMAGE:-} ]]; then
 python3 -c "import json,sys;p=json.load(open(sys.argv[1]));assert any(c.get('owner',{}).get('component')=='hysteria' and c['owner']['installation'] and c['owner']['port']==24445 for c in p['changes'])" "$d/absent-plan"
fi
python3 - "$d/absent-plan" "$peer" <<'PYPLAN'
import json,sys
plan=json.load(open(sys.argv[1]))
ssh=next(e for e in plan['entries'] if e['reason']=='Management SSH')
assert not ssh.get('source') and ssh['port']==int(sys.argv[2].split()[3])
assert {80,443,9443} <= {e['port'] for e in plan['entries'] if e.get('direction')=='incoming'}
assert plan['changes'] and plan['policies']['incoming']=='DROP'
PYPLAN
docker exec "$c" sh -ec '
 export LAZ_INSTALLER_STATE=/var/lib/lazgate-installer LAZ_INSTALLER_RUNTIME=/root/fixture-assets LAZ_INSTALLER_RELEASE=v0.0.1
 export LAZ_NAME=fixture LAZ_DOMAIN=panel.test LAZ_TIMEZONE=UTC
 mkdir -p /opt/lazgate/caddy-sites
 echo native-v1 >/opt/lazgate/.lazgate-installation
 test ! -x /usr/sbin/ufw
 echo "ufw ufw/enable boolean true" | debconf-set-selections
 bash /root/fixture-assets/native.sh packages
 test ! -x /usr/sbin/ufw
 test ! -f /var/lib/lazgate-installer/ufw-package.json
 LAZ_INSTALLER_ENABLE_UFW=1 bash /root/fixture-assets/native.sh ufw
 test "$(ufw status)" = "Status: inactive"
 grep -qx ENABLED=no /etc/ufw/ufw.conf
 python3 /root/fixture-assets/ufw_activation.py package panel
 echo "PASS: package phase honored consent and kept UFW inactive despite a host preseed"
'

docker exec "$c" /var/lib/lazgate-installer/lazgate-installer -mode ufw-register -user root -connection "$peer" -public "$pub"
docker exec -i "$c" sh -eu <<'SETUP'
iptables -S >/tmp/kernel4
ip6tables -S >/tmp/kernel6
sha256sum /etc/ufw/user.rules /etc/ufw/user6.rules >/tmp/before
mkdir -p /opt/lazgate/keys /root/fixture-http
echo healthy >/root/fixture-http/healthz
echo '{"domain":"panel.test"}' >/var/lib/lazgate-installer/initial-settings.json
echo "$(hostname -I | cut -d' ' -f1) panel.test" >>/etc/hosts
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj '/CN=panel.test' \
  -addext 'subjectAltName=DNS:panel.test' -addext 'basicConstraints=critical,CA:FALSE' \
  -keyout /root/fixture.key -out /opt/lazgate/keys/agent-grpc.crt 2>/dev/null
cp /opt/lazgate/keys/agent-grpc.crt /usr/local/share/ca-certificates/panel-fixture.crt
update-ca-certificates >/dev/null
cat >/root/fixture-http.py <<'PYTHON'
import os, ssl, sys
from http.server import HTTPServer, SimpleHTTPRequestHandler
port = int(sys.argv[1])
os.chdir('/root/fixture-http')
server = HTTPServer(('127.0.0.1' if port == 8088 else '', port), SimpleHTTPRequestHandler)
if port == 443:
    ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    ctx.load_cert_chain('/opt/lazgate/keys/agent-grpc.crt', '/root/fixture.key')
    server.socket = ctx.wrap_socket(server.socket, server_side=True)
server.serve_forever()
PYTHON
systemd-run --unit=lazgate python3 /root/fixture-http.py 8088
systemd-run --unit=lazgate-caddy python3 /root/fixture-http.py 443
systemd-run --unit=fixture-grpc openssl s_server -quiet -ign_eof -accept 9443 -alpn h2 -cert /opt/lazgate/keys/agent-grpc.crt -key /root/fixture.key
SETUP
docker exec "$c" systemd-run --unit=lazgate-installer /var/lib/lazgate-installer/lazgate-installer -mode serve
for ((i=0;i<30;i++)); do
 if access=$(docker exec "$c" /var/lib/lazgate-installer/lazgate-installer -mode connect 2>/dev/null); then break; fi
 sleep 1
done
read -r _ _ operation <<<"$access"
test "${#operation}" = 36
# A valid launcher registration and an installed package do not authorize
# activation while the draft is still awaiting the user's choice.
if docker exec "$c" python3 /root/fixture-assets/ufw_activation.py start "$operation"; then exit 1; fi
docker exec "$c" sh -ec 'test "$(ufw status)" = "Status: inactive"; test ! -f /var/lib/lazgate-installer/ufw.json'
# Simulate the confirmed package plan that the web runner stores before
# starting panel installation. The same receipt is used on continuation.
docker exec -i "$c" python3 -c "import json,pathlib,sys;p=pathlib.Path('/var/lib/lazgate-installer/state.json');s=json.loads(p.read_text());s['config']['enable_ufw']=True;s['ufw_selection']={'mode':'absent','plan':json.load(sys.stdin)};p.write_text(json.dumps(s))" <"$d/absent-plan"
# Changing a single reviewed permission must invalidate consent even with the same defaults.
docker exec "$c" python3 -c "import json,pathlib;p=pathlib.Path('/var/lib/lazgate-installer/state.json');s=json.loads(p.read_text());e=next(e for e in s['ufw_selection']['plan']['entries'] if e['reason']=='Management SSH');e['source']='192.0.2.87/32';p.write_text(json.dumps(s))"
if docker exec "$c" python3 /root/fixture-assets/ufw_activation.py start "$operation"; then exit 1; fi
docker exec "$c" sh -ec 'test ! -f /var/lib/lazgate-installer/ufw.json'
docker exec -i "$c" python3 -c "import json,pathlib,sys;p=pathlib.Path('/var/lib/lazgate-installer/state.json');s=json.loads(p.read_text());s['ufw_selection']['plan']=json.load(sys.stdin);p.write_text(json.dumps(s))" <"$d/absent-plan"
docker exec "$c" sed -i 's/^DEFAULT_FORWARD_POLICY="DROP"/DEFAULT_FORWARD_POLICY="REJECT"/' /etc/default/ufw
if docker exec "$c" python3 /root/fixture-assets/ufw_activation.py start "$operation"; then exit 1; fi
docker exec "$c" sh -ec 'test "$(ufw status)" = "Status: inactive"; sha256sum -c /tmp/before; test ! -f /var/lib/lazgate-installer/ufw.json'
docker exec "$c" sed -i 's/^DEFAULT_FORWARD_POLICY="REJECT"/DEFAULT_FORWARD_POLICY="DROP"/' /etc/default/ufw
echo 'PASS: changed FORWARD policy invalidated the accepted package plan'
python3 deploy/generate-launchers.py --release v0.0.1 --output-dir "$d"
mkdir "$d/bin"
cat >"$d/ssh-config" <<EOF
Host 127.0.0.1
  IdentityFile "$d/bootstrap"
  UserKnownHostsFile "$d/known"
  StrictHostKeyChecking yes
EOF
real_ssh=$(command -v ssh)
printf '#!/bin/sh\nexec "%s" -F "%s/ssh-config" "$@"\n' "$real_ssh" "$d" >"$d/bin/ssh"
for opener in open xdg-open; do printf '#!/bin/sh\nexit 0\n' >"$d/bin/$opener"; done
chmod +x "$d"/bin/*
scenarios=(rollback changed_rules broken_https confirm)
if [[ -n ${LAZGATE_HYSTERIA_PROBE_IMAGE:-} ]]; then
 # The live proxy opens its TCP test through Hysteria to the fixture HTTPS server.
 docker exec "$c" ip addr add 1.1.1.1/32 dev lo
 scenarios=(confirm)
fi
for scenario in "${scenarios[@]}"; do
 if [[ $scenario == broken_https ]]; then
   # Switch to a pre-existing, restrictive configuration for the next two
   # installations. The host already permits HTTPS to dynamic destinations.
   docker exec "$c" sh -ec 'ufw default deny outgoing; ufw allow out 443/tcp; sha256sum /etc/ufw/user.rules /etc/ufw/user6.rules >/tmp/restricted-before'
   docker exec "$c" /var/lib/lazgate-installer/lazgate-installer -mode ufw-plan -connection "$peer" >"$d/restricted-plan"
   docker exec -i "$c" python3 -c "import json,pathlib,sys;p=pathlib.Path('/var/lib/lazgate-installer/state.json');s=json.loads(p.read_text());plan=json.load(sys.stdin);assert plan['policies']['outgoing']=='DROP';s['ufw_selection']={'mode':'inactive','plan':plan};p.write_text(json.dumps(s))" <"$d/restricted-plan"
 fi
 docker exec "$c" python3 /root/fixture-assets/ufw_activation.py start "$operation"
 docker exec "$c" ufw status | head -1
 if [[ $scenario == rollback ]]; then
   for ((i=0;i<145;i++)); do
    if docker exec "$c" python3 -c "import json,sys;sys.exit(json.load(open('/var/lib/lazgate-installer/ufw.json'))['phase']!='rolled_back')"; then break; fi
    sleep 1
   done
   docker exec "$c" sh -ec 'test "$(ufw status)" = "Status: inactive"; sha256sum -c /tmp/before; iptables -S | diff /tmp/kernel4 -; ip6tables -S | diff /tmp/kernel6 -; systemctl is-active --quiet lazgate; systemctl is-active --quiet lazgate-caddy'
   docker exec "$c" rm /var/lib/lazgate-installer/ufw.json
   echo "PASS: timeout restored IPv4/IPv6 rules and kept panel units running"
 elif [[ $scenario == changed_rules ]]; then
   docker exec "$c" /var/lib/lazgate-installer/lazgate-installer -mode ufw-active-plan >/dev/null
   docker exec "$c" ufw --force delete allow in proto tcp from 0.0.0.0/0 to 0.0.0.0/0 port 9443
   if docker exec "$c" /var/lib/lazgate-installer/lazgate-installer -mode ufw-active-plan >"$d/check" 2>&1; then exit 1; fi
   grep -q '9443' "$d/check"
   attempt=$(docker exec "$c" python3 -c "import json;print(json.load(open('/var/lib/lazgate-installer/ufw.json'))['id'])")
   proof=$(ssh -F "$d/ssh-config" -S none -o IdentityAgent=none -o IdentitiesOnly=yes -i "$d/probe" -p "$port" root@127.0.0.1 true)
   if printf '%s\n' "$proof" | docker exec -i "$c" python3 /root/fixture-assets/ufw_activation.py confirm "$attempt"; then exit 1; fi
   docker exec "$c" python3 -c "import json;r=json.load(open('/var/lib/lazgate-installer/ufw.json'));assert (r['phase'],r['failed_check'])==('rolled_back','ufw_rules')"
   docker exec "$c" rm /var/lib/lazgate-installer/ufw.json
   echo 'PASS: missing 9443 blocks active-UFW preflight and invalidates SSH confirmation'
 elif [[ $scenario == broken_https ]]; then
   docker exec "$c" mv /root/fixture-http/healthz /root/fixture-http/disabled
   # Only break the HTTPS virtual host. The application health endpoint stays available.
   docker exec "$c" sed -i "s|os.chdir('/root/fixture-http')|os.chdir('/tmp' if port == 8088 else '/root/fixture-http')|" /root/fixture-http.py
   docker exec "$c" sh -ec 'echo healthy >/tmp/healthz; systemctl restart lazgate'
   attempt=$(docker exec "$c" python3 -c "import json; print(json.load(open('/var/lib/lazgate-installer/ufw.json'))['id'])")
   proof=$(ssh -F "$d/ssh-config" -S none -o IdentityAgent=none -o IdentitiesOnly=yes -i "$d/probe" -p "$port" root@127.0.0.1 true)
   if printf '%s\n' "$proof" | docker exec -i "$c" python3 /root/fixture-assets/ufw_activation.py confirm "$attempt"; then exit 1; fi
   docker exec "$c" python3 -c "import json;r=json.load(open('/var/lib/lazgate-installer/ufw.json'));assert (r['phase'],r['failed_check'],r['package_installed'])==('rolled_back','public_https',True)"
   docker exec "$c" sh -ec 'mv /root/fixture-http/disabled /root/fixture-http/healthz; rm /var/lib/lazgate-installer/ufw.json'
   docker exec "$c" sha256sum -c /tmp/restricted-before
   docker exec "$c" grep -Fxq 'DEFAULT_OUTPUT_POLICY="DROP"' /etc/default/ufw
   echo 'PASS: failed HTTPS restored UFW, restrictive OUTPUT policy and pre-existing HTTPS permission'
 else
   # Reopen the real release launcher. Registration rotates the temporary
   # key within the original deadline. Its own HTTP poll must commit the proof.
   no_proxy='' NO_PROXY='' http_proxy=http://127.0.0.1:1 PATH="$d/bin:$PATH" FIXTURE_DIR="$d" FIXTURE_PORT="$port" FIXTURE_CONTAINER="$c" expect <<'EXPECT'
log_user 0
set timeout 40
spawn sh "$env(FIXTURE_DIR)/install.sh"
expect "VPS"
send "127.0.0.1\r"
expect "22"
send "$env(FIXTURE_PORT)\r"
expect "root"
send "root\r"
expect {
    "http://127.0.0.1:" {}
    eof {exit 1}
    timeout {exit 1}
}
set ok 0
for {set i 0} {$i < 45} {incr i} {
    if {![catch {exec docker exec $env(FIXTURE_CONTAINER) python3 -c {import json;assert json.load(open('/var/lib/lazgate-installer/ufw.json'))['phase']=='confirmed'}}]} {
        set ok 1
        break
    }
    after 1000
}
send "\003"
close
wait
exit [expr {!$ok}]
EXPECT
   docker exec "$c" python3 -c "import json;assert json.load(open('/var/lib/lazgate-installer/ufw.json'))['phase']=='confirmed'"
   docker exec "$c" ufw reload
   docker exec "$c" ufw status | sed -n '1p' | grep -Fx 'Status: active'
   target=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$c")
   docker run --rm --entrypoint ssh-keyscan "$image" -4 -T 5 -t ed25519 "$target" | grep -q ' ssh-ed25519 '
   echo 'PASS: SSH reachable from the launcher and from a second address after activation'
   docker exec -i -w /root/fixture-assets "$c" python3 - "$operation" <<'RESUME'
import json,sys
from runner import Operation
op=Operation('/var/lib/lazgate-installer')
try:
    assert op.state['id']==sys.argv[1]
    for _ in range(2):
        op.phase('packages', op.state['config'])
        op.activate_firewall()
        assert json.loads((op.directory/'ufw.json').read_text())['phase']=='confirmed'
finally:
    op.close()
RESUME
   echo 'PASS: repeated package preparation resumed the confirmed firewall operation'

   if [[ -n ${LAZGATE_HYSTERIA_PROBE_IMAGE:-} ]]; then
     docker exec -w /root/fixture-assets "$c" python3 -c "from ufw_activation import read,life,txn;r=read();c=next(c for c in r['intent'] if c.get('owner',{}).get('component')=='hysteria');assert txn.existing_owner(life,c)==txn.ownership_record(life,c)"
     docker exec "$c" systemctl is-active --quiet hysteria-server
     echo 'PASS: existing Hysteria, SSH and panel paths confirmed with persistent component rule ownership'
     # A stopped MASQUE listener shares IPv4 TCP/9443 with the panel.
     docker exec -i "$c" sh -ec 'install -d -m700 /etc/masque; cat >/etc/masque/masque.toml' <<'MASQUE'
[[listeners]]
listen_addr="0.0.0.0:9443"
transport="http2"
MASQUE
     docker exec "$c" sh -ec 'touch /opt/lazgate/caddy-sites/hysteria.caddy; systemctl stop lazgate lazgate-caddy fixture-grpc; exec 7<>/run/lazgate-host.lock; flock -x 7; /var/lib/lazgate-installer/lazgate-installer -mode ufw-uninstall'
     docker exec "$c" python3 -c "import json;r=json.load(open('/var/lib/lazgate-installer/ufw.json'));assert any(c['family']==4 and c['args'][-1]=='9443' for c in r['intent'])"
     docker exec "$c" sh -ec 'rm /etc/masque/masque.toml; rmdir /etc/masque; exec 7<>/run/lazgate-host.lock; flock -x 7; /var/lib/lazgate-installer/lazgate-installer -mode ufw-uninstall'
     docker exec "$c" python3 -c "import json;ports={c['args'][-1] for c in json.load(open('/var/lib/lazgate-installer/ufw.json'))['intent']};assert {'22','80','443','24445'} <= ports and '9443' not in ports,ports"
     echo 'PASS: shared-host uninstall removed 9443 and kept SSH, VPN and Caddy permissions'
     continue
   fi
   # The OpenSSL listener accepts both families. Give the fixture a public-scope
   # IPv6 address and exercise read-only admission separately for that family.
   docker exec "$c" ip -6 addr add 2001:db8:99::1/128 dev lo
   docker exec "$c" /var/lib/lazgate-installer/lazgate-installer -mode grpc-families | grep -Fx '[4,6]'
   for webport in 80 443; do docker exec "$c" ufw allow in proto tcp from ::/0 to ::/0 port "$webport"; done
   if docker exec "$c" /var/lib/lazgate-installer/lazgate-installer -mode ufw-active-plan >"$d/check6" 2>&1; then exit 1; fi
   grep -q 'IPv6.*9443' "$d/check6"
   docker exec "$c" ufw allow in proto tcp from ::/0 to ::/0 port 9443
   docker exec "$c" /var/lib/lazgate-installer/lazgate-installer -mode ufw-active-plan >/dev/null
   echo 'PASS: dual-stack gRPC requires a separate IPv6 permission'
   docker exec "$c" systemctl stop lazgate lazgate-caddy fixture-grpc
   docker exec "$c" sh -ec 'exec 7<>/run/lazgate-host.lock; flock -x 7; /var/lib/lazgate-installer/lazgate-installer -mode ufw-uninstall'
   docker exec "$c" python3 -c "import json;r=json.load(open('/var/lib/lazgate-installer/ufw.json'));assert {i['args'][-1] for i in r['intent']}=={'22'}"
   ssh -F "$d/ssh-config" -S none -o BatchMode=yes -p "$port" root@127.0.0.1 true
   echo 'PASS: uninstall removed unused panel rules and retained working management SSH'
 fi
done
