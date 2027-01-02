#!/bin/bash
# Run inside the ephemeral systemd fixture only. No kernel module installation.
set -euo pipefail
test -f /run/shoes-disposable-fixture
umask 077
units=(awg-quick@awg0 awg-peer awg-session laz-masque neighbor-echo)
probe() {
 for proto in http2 http3; do
  laz-masque-probe masque.example.org:51827 --server-name masque.example.org --resolve 127.0.0.1 \
    --ca-cert /etc/masque/server.crt --transport "$proto" --username test --password-stdin \
    --tcp-target 127.0.0.1:51829 --tcp-mode echo --udp-target 127.0.0.1:51829 --udp-mode echo </run/masque-password
 done
}
snapshot() {
 for unit in "${units[@]}"; do
  systemctl is-active --quiet "$unit"
  systemctl show "$unit" -p MainPID -p InvocationID
 done
 ufw status | grep -E '5182[47]/|awg0'
 ip -o -4 addr show dev awg0
 awg show awg0 public-key
 sha256sum /etc/amnezia/amneziawg/awg0.conf /etc/masque/* /usr/local/bin/{awg,amneziawg-go,laz-masque-server,laz-masque-probe}
 stat -c '%U:%G:%a' /etc/amnezia/amneziawg/awg0.conf /etc/masque/*
}
if [[ $1 == verify ]]; then
 snapshot | cmp - /run/other-vpns.before
 probe
 before=$(cat /run/awg-count)
 sleep 1
 test "$(cat /run/awg-count)" -gt "$before"
 echo "AmneziaWG TCP/UDP exchanges $(cat /run/awg-count), MASQUE HTTP/2 and HTTP/3 verified"
 exit
fi
test "$1" = start
mkdir -p /etc/amnezia/amneziawg /etc/masque
ip netns add client
ip link add underlay type veth peer name peer
ip link set peer netns client
ip addr add 192.0.2.1/30 dev underlay
ip link set underlay up
ip -n client link set lo up
ip -n client addr add 192.0.2.2/30 dev peer
ip -n client link set peer up
ufw allow 51824/udp comment amnezia
ufw allow in on awg0 to any port 51829
ufw allow 51827/tcp comment masque
ufw allow 51827/udp comment masque
systemd-run --unit=awg-quick@awg0 /usr/local/bin/amneziawg-go -f awg0
systemd-run --unit=awg-peer /usr/sbin/ip netns exec client /usr/local/bin/amneziawg-go -f awg1
for _ in {1..50};do
 if [[ -S /run/amneziawg/awg0.sock && -S /run/amneziawg/awg1.sock ]];then break;fi
 sleep .1
done
awg genkey >/run/server-key
awg genkey >/run/peer-key
cat >/etc/amnezia/amneziawg/awg0.conf <<EOF
[Interface]
PrivateKey = $(cat /run/server-key)
ListenPort = 51824
Jc = 3
Jmin = 15
Jmax = 45
[Peer]
PublicKey = $(awg pubkey </run/peer-key)
AllowedIPs = 10.77.0.2/32
EOF
cat >/run/peer.conf <<EOF
[Interface]
PrivateKey = $(cat /run/peer-key)
Jc = 3
Jmin = 15
Jmax = 45
[Peer]
PublicKey = $(awg pubkey </run/server-key)
AllowedIPs = 10.77.0.1/32
Endpoint = 192.0.2.1:51824
EOF
awg setconf awg0 /etc/amnezia/amneziawg/awg0.conf
ip netns exec client awg setconf awg1 /run/peer.conf
ip addr add 10.77.0.1/24 dev awg0
ip link set awg0 up
ip -n client addr add 10.77.0.2/24 dev awg1
ip -n client link set awg1 up
systemd-run --unit=neighbor-echo /usr/bin/python3 /run/neighbors.py serve
cd /etc/masque
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 -subj /CN=masque.example.org -addext subjectAltName=DNS:masque.example.org -keyout server.key -out server.crt
openssl rand -hex 18 >/run/masque-password
hash=$(laz-masque-server hash-password </run/masque-password)
cat >masque.toml <<EOF
[tls]
cert_path = "/etc/masque/server.crt"
key_path = "/etc/masque/server.key"
[tcp_proxy]
enabled = true
allow_targets = ["127.0.0.1/32"]
deny_targets = []
[udp_proxy]
enabled = true
allow_targets = ["127.0.0.1/32"]
deny_targets = []
[ip_proxy]
enabled = false
EOF
for proto in http2 http3; do
 cat >>masque.toml <<EOF
[[listeners]]
listen_addr = "127.0.0.1:51827"
transport = "$proto"
shards = 1
[listeners.auth]
enabled = true
mode = "basic"
[[listeners.auth.users]]
id = "$(cat /proc/sys/kernel/random/uuid)"
username = "test"
password_hash = "$hash"
EOF
done
laz-masque-server -c /etc/masque/masque.toml check-config
systemd-run --unit=laz-masque /usr/local/bin/laz-masque-server -c /etc/masque/masque.toml
systemd-run --unit=awg-session /usr/sbin/ip netns exec client /usr/bin/python3 /run/neighbors.py peer
for _ in {1..60};do
 if test -s /run/awg-count && grep -q 51827 < <(ss -H -lun 'sport = :51827'); then break;fi
 sleep .2
done
test -s /run/awg-count
probe
snapshot >/run/other-vpns.before
