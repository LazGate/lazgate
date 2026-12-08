set -eu
useradd -M masque
for ns in amnezia-ip masque-ip exit target; do
 ip netns add "$ns"
 ip -n "$ns" link set lo up
done
pair() {
 # The first side lives in the cascade host.
 nic=$1 ns=$2 peer=$3 subnet4=$4 subnet6=$5 mtu=$6
 ip link add "$nic" type veth peer name "$peer" netns "$ns"
 ip addr add "$subnet4.1/24" dev "$nic"
 ip addr add "$subnet6::1/64" dev "$nic" nodad
 ip link set "$nic" mtu "$mtu" up
 ip -n "$ns" addr add "$subnet4.2/24" dev "$peer"
 ip -n "$ns" addr add "$subnet6::2/64" dev "$peer" nodad
 ip -n "$ns" link set "$peer" mtu "$mtu" up
}
pair awg0 amnezia-ip client0 10.77.1 fd00:1 1500
pair masque0 masque-ip client0 10.77.2 fd00:2 1420
pair lz-awg-out exit tunnel 10.77.3 fd00:3 1340
pair wan exit wan-peer 10.77.4 fd00:4 1500
ip -n exit link add egress type veth peer name target0 netns target
ip -n exit addr add 10.77.5.1/24 dev egress
ip -n exit addr add fd00:5::1/64 dev egress nodad
ip -n exit link set egress up
ip -n target link set target0 up
ip -n target addr add 10.77.5.2/24 dev target0
ip -n target addr add fd00:5::2/64 dev target0 nodad
ip -n target route add default via 10.77.5.1
ip -n target -6 route add default via fd00:5::1
ip -n amnezia-ip route add default via 10.77.1.1
ip -n amnezia-ip -6 route add default via fd00:1::1
ip -n masque-ip route add default via 10.77.2.1
ip -n masque-ip -6 route add default via fd00:2::1
ip route add 198.51.100.0/24 via 10.77.4.2
ip -6 route add 2001:db8:5::/64 via fd00:4::2
ip -n exit route add 198.51.100.0/24 via 10.77.5.2
ip -n exit -6 route add 2001:db8:5::/64 via fd00:5::2
# A veth substitutes for the L3 tunnel. The exit resolves every IP on it.
exit_mac=$(ip -n exit -o link show dev tunnel | awk '{for (i=1;i<NF;i++) if ($i=="link/ether") {print $(i+1); exit}}')
for i in 10 11 12 13 14 15 16; do
 ip -n target addr add "198.51.100.$i/32" dev lo
 ip -n target addr add "2001:db8:5::$i/128" dev lo nodad
 ip neigh replace "198.51.100.$i" lladdr "$exit_mac" nud permanent dev lz-awg-out
 ip -6 neigh replace "2001:db8:5::$i" lladdr "$exit_mac" nud permanent dev lz-awg-out
done
sysctl -qw net.ipv4.ip_forward=1 net.ipv6.conf.all.forwarding=1
ip netns exec exit sysctl -qw net.ipv4.ip_forward=1 net.ipv6.conf.all.forwarding=1 # no host networking
for cmd in iptables ip6tables; do
 "$cmd" -t nat -A POSTROUTING -o wan -j MASQUERADE
 # Sentinels for unrelated rules, including a hand-managed TCPMSS target.
 "$cmd" -t mangle -A POSTROUTING -o lo -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --set-mss 1100
done
if test "$with_ufw" = yes; then
 ufw default deny incoming
 ufw default deny routed
 for dev in awg0 masque0; do
  for out in lz-awg-out wan; do
   ufw route allow in on "$dev" out on "$out" to any port 28443 proto tcp
   ufw route allow in on "$dev" out on "$out" to any port 28444 proto udp
  done
 done
 ufw --force enable
 ufw version
fi

mkdir -p /tmp/https
openssl req -x509 -newkey rsa:2048 -nodes -keyout /tmp/https.key -out /tmp/https.crt -subj /CN=fixture -days 1 >/dev/null 2>&1
dd if=/dev/urandom of=/tmp/https/payload bs=1024 count=128 status=none
cat >/tmp/serve.py <<'PY'
import functools
import http.server
import socket
import socketserver
import ssl
import threading

handler = functools.partial(http.server.SimpleHTTPRequestHandler, directory="/tmp/https")
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain("/tmp/https.crt", "/tmp/https.key")

class Server4(http.server.ThreadingHTTPServer):
    def server_bind(self):
        socketserver.TCPServer.server_bind(self)

class Server6(Server4):
    address_family = socket.AF_INET6
    def server_bind(self):
        self.socket.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, 1)
        super().server_bind()

def udp_sink(family, addr):
    sock = socket.socket(family, socket.SOCK_DGRAM)
    if family == socket.AF_INET6:
        sock.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, 1)
    sock.bind((addr, 28444))
    while True:
        data, peer = sock.recvfrom(65535)
        sock.sendto(data[:1], peer)

for family, addr in [(socket.AF_INET, "0.0.0.0"), (socket.AF_INET6, "::")]:
    server_type = Server6 if family == socket.AF_INET6 else Server4
    server = server_type((addr, 28443), handler)
    server.socket = context.wrap_socket(server.socket, server_side=True)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    echo_addr = "2001:db8:5::13" if family == socket.AF_INET6 else "198.51.100.13"
    threading.Thread(target=udp_sink, args=(family, echo_addr), daemon=True).start()
print("ready", flush=True)
threading.Event().wait()
PY
ip netns exec target python3 /tmp/serve.py >/tmp/listeners.log 2>&1 &
for i in $(seq 1 50); do
 if grep -q '^ready$' /tmp/listeners.log; then break; fi
 sleep .1
done
grep -q '^ready$' /tmp/listeners.log || { cat /tmp/listeners.log; exit 1; }
