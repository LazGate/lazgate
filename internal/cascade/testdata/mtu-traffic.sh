if test "$with_ufw" = yes; then ufw reload; fi
get() {
 family=$1 addr=$2
 shift 2
 case "$family" in 6) addr="[$addr]" ;; esac
 "$@" curl -ksSf --noproxy '*' --max-time 4 "https://$addr:28443/payload" >/tmp/download
 cmp /tmp/https/payload /tmp/download
}

capture() {
 name=$1 iface=$2
 shift 2
 "$@" tcpdump --immediate-mode -i "$iface" -U -s 150 -w "/tmp/$name.pcap" 'tcp port 28443' >/tmp/"$name".log 2>&1 &
 capture_pid=$!
 for i in $(seq 1 50); do
  if grep -q 'listening on' /tmp/"$name".log; then break; fi
  sleep .1
 done
 grep -q 'listening on' /tmp/"$name".log
}

read_capture() {
 name=$1 pid=$2
 kill -INT "$pid"
 wait "$pid" || :
 tcpdump -nr "/tmp/$name.pcap" >/tmp/"$name".packets
}

capture tunnel tunnel ip netns exec exit
tunnel_capture=$capture_pid
capture direct wan-peer ip netns exec exit
direct_capture=$capture_pid
if test "$check_awg" = yes; then
 capture awg-response client0 ip netns exec amnezia-ip
 awg_capture=$capture_pid
 get 4 198.51.100.10 ip netns exec amnezia-ip
 get 6 2001:db8:5::10 ip netns exec amnezia-ip
fi
if test "$check_masque" = yes; then
 capture masque-response client0 ip netns exec masque-ip
 masque_capture=$capture_pid
 get 4 198.51.100.10 ip netns exec masque-ip
 get 6 2001:db8:5::10 ip netns exec masque-ip
 get 4 198.51.100.10 runuser -u masque --
 get 6 2001:db8:5::10 runuser -u masque --
 for bin in iptables ip6tables; do
  "$bin" -t mangle -nvxL LZC_MSS_IN | awk '$3=="TCPMSS" && $1>0 { ok=1 } END { exit !ok }'
 done
fi
get 4 198.51.100.11 runuser -u masque --
get 6 2001:db8:5::11 runuser -u masque --

# A client that already offers a smaller MSS must keep it.
ip netns exec amnezia-ip python3 - <<'PY'
import socket
with socket.socket() as sock:
    sock.setsockopt(socket.IPPROTO_TCP, socket.TCP_MAXSEG, 900)
    sock.settimeout(4)
    sock.connect(("198.51.100.10", 28443))
PY
read_capture tunnel "$tunnel_capture"
read_capture direct "$direct_capture"
grep -E 'IP .*\.28443: Flags \[S\].*mss 1300,' /tmp/tunnel.packets
grep -E 'IP6 .*\.28443: Flags \[S\].*mss 1280,' /tmp/tunnel.packets
grep -E 'IP .*198\.51\.100\.11\.28443: Flags \[S\].*mss 1460,' /tmp/direct.packets
grep -E 'IP6 .*2001:db8:5::11\.28443: Flags \[S\].*mss 1440,' /tmp/direct.packets
if test "$check_awg" = yes; then
 grep -E 'IP .*\.28443: Flags \[S\].*mss 900,' /tmp/tunnel.packets
 read_capture awg-response "$awg_capture"
 grep -E 'IP .*\.28443 .*Flags \[S\.\].*mss 1300,' /tmp/awg-response.packets
 grep -E 'IP6 .*\.28443 .*Flags \[S\.\].*mss 1280,' /tmp/awg-response.packets
fi
if test "$check_masque" = yes; then
 read_capture masque-response "$masque_capture"
 grep -E 'IP .*\.28443 .*Flags \[S\.\].*mss 1300,' /tmp/masque-response.packets
 grep -E 'IP6 .*\.28443 .*Flags \[S\.\].*mss 1280,' /tmp/masque-response.packets
fi

# A second hop supplies real IPv4 frag-needed and IPv6 PTB. MSG_ERRQUEUE
# asserts the returned ICMP type/code and MTU after reverse NAT.
ip -n exit link set egress mtu 1280
ip -n target link set target0 mtu 1280
cat >/tmp/pmtu.py <<'PY'
import errno
import socket
import struct
import sys

family, addr, mark, size, expected, mode = sys.argv[1:]
ipv6 = family == "6"
level = socket.IPPROTO_IPV6 if ipv6 else socket.IPPROTO_IP
recv_error = 25 if ipv6 else 11  # IPV6_RECVERR / IP_RECVERR
mtu_discover = 23 if ipv6 else 10  # IPV6_MTU_DISCOVER / IP_MTU_DISCOVER
with socket.socket(socket.AF_INET6 if ipv6 else socket.AF_INET, socket.SOCK_DGRAM) as sock:
    sock.setsockopt(level, mtu_discover, 2)  # IP_PMTUDISC_DO
    sock.setsockopt(level, recv_error, 1)
    if mark != "0":
        sock.setsockopt(socket.SOL_SOCKET, socket.SO_MARK, int(mark, 0))
    sock.connect((addr, 28444))
    sock.settimeout(2)
    sock.send(b"x" * int(size))
    if mode == "small":
        assert sock.recv(1) == b"x"
    elif mode == "blocked":
        try:
            sock.recv(1)
        except TimeoutError:
            sock.setblocking(False)
            try:
                sock.recvmsg(1, 128, socket.MSG_ERRQUEUE | socket.MSG_DONTWAIT)
            except BlockingIOError:
                print(f"IPv{family} PTB absent with injected DROP", flush=True)
            else:
                raise AssertionError("a PTB passed the injected DROP")
        else:
            raise AssertionError("oversized UDP unexpectedly delivered")
    else:
        try:
            sock.recv(1)
        except OSError as err:
            assert err.errno == errno.EMSGSIZE, err
        else:
            raise AssertionError("no packet-size error")
        received = []
        for typ, name, data in sock.recvmsg(1, 128, socket.MSG_ERRQUEUE | socket.MSG_DONTWAIT)[1]:
            if (typ, name) == (level, recv_error):
                code, origin, icmp_type, icmp_code, _, mtu, _ = struct.unpack("=IBBBBII", data[:16])
                received.append((code, origin, icmp_type, icmp_code, mtu))
        assert received == [(errno.EMSGSIZE, 3 if ipv6 else 2, 2 if ipv6 else 3, 0 if ipv6 else 4, int(expected))], received
        print(f"IPv{family} ICMP type/code and MTU {expected} verified", flush=True)
PY
# A marked socket simulates the outer AWG UDP path independently of forwarded traffic.
python3 /tmp/pmtu.py 4 198.51.100.12 0x40000000 1300 1280 error
python3 /tmp/pmtu.py 6 2001:db8:5::12 0x40000000 1300 1280 error
if test "$check_awg" = yes; then source=amnezia-ip; else source=masque-ip; fi
# Below the path MTU, the same UDP path works.
ip netns exec "$source" python3 /tmp/pmtu.py 4 198.51.100.13 0 1252 0 small
ip netns exec "$source" python3 /tmp/pmtu.py 6 2001:db8:5::13 0 1232 0 small
# Reverse NAT relays the downstream router's errors to the client.
ip netns exec "$source" python3 /tmp/pmtu.py 4 198.51.100.14 0 1300 1280 error
ip netns exec "$source" python3 /tmp/pmtu.py 6 2001:db8:5::14 0 1290 1280 error
# Oversize at the entry itself generates the error locally (OUTPUT).
ip netns exec "$source" python3 /tmp/pmtu.py 4 198.51.100.15 0 1340 1340 error
ip netns exec "$source" python3 /tmp/pmtu.py 6 2001:db8:5::15 0 1340 1340 error
# One external rule makes PMTUD fail even though new MSS-limited HTTPS worked.
iptables -I FORWARD -i lz-awg-out -p icmp --icmp-type fragmentation-needed -m comment --comment fixture-pmtu-drop -j DROP
ip6tables -I FORWARD -i lz-awg-out -p ipv6-icmp --icmpv6-type packet-too-big -m comment --comment fixture-pmtu-drop -j DROP
ip netns exec "$source" python3 /tmp/pmtu.py 4 198.51.100.16 0 1300 0 blocked
ip netns exec "$source" python3 /tmp/pmtu.py 6 2001:db8:5::16 0 1290 0 blocked
iptables -nvxL FORWARD | awk '$3=="DROP" && /fixture-pmtu-drop/ && $1>0 {ok=1} END {exit !ok}'
ip6tables -nvxL FORWARD | awk '$3=="DROP" && /fixture-pmtu-drop/ && $1>0 {ok=1} END {exit !ok}'
iptables -D FORWARD -i lz-awg-out -p icmp --icmp-type fragmentation-needed -m comment --comment fixture-pmtu-drop -j DROP
ip6tables -D FORWARD -i lz-awg-out -p ipv6-icmp --icmpv6-type packet-too-big -m comment --comment fixture-pmtu-drop -j DROP
ip netns exec "$source" python3 /tmp/pmtu.py 4 198.51.100.16 0 1300 1280 error
ip netns exec "$source" python3 /tmp/pmtu.py 6 2001:db8:5::16 0 1290 1280 error
