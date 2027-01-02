#!/bin/bash
# This host runs only inside the disposable installation test.
set -euo pipefail
test -f /run/shoes-disposable-fixture
umask 077
mkdir /etc/hysteria
cd /etc/hysteria
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 -subj /CN=neighbor.example.org -addext subjectAltName=DNS:neighbor.example.org -keyout server.key -out server.crt
password=$(openssl rand -hex 24)
cat >config.yaml <<YAML
listen: 127.0.0.1:51821
tls:
  cert: /etc/hysteria/server.crt
  key: /etc/hysteria/server.key
auth:
  type: password
  password: "$password"
YAML
cat >client.yaml <<YAML
server: 127.0.0.1:51821
auth: "$password"
tls:
  sni: neighbor.example.org
  ca: /etc/hysteria/server.crt
tcpForwarding:
  - listen: 127.0.0.1:51822
    remote: 127.0.0.1:51823
YAML
ufw allow 51821/udp comment hysteria
ufw status | grep hysteria >/run/hy2.rules
systemd-run --unit=hysteria-server /usr/local/bin/hysteria server -c /etc/hysteria/config.yaml --disable-update-check
for i in {1..50};do
 if ss -H -lun 'sport = :51821' | grep -q 51821; then break;fi
 sleep .2
done
systemd-run --unit=hy2-client /usr/local/bin/hysteria client -c /etc/hysteria/client.yaml --disable-update-check
cat >/run/stream.py <<'PY'
import socket
import time
from pathlib import Path

with socket.create_server(('127.0.0.1',51823)) as server:
    server.settimeout(4)
    for i in range(50):
        try:
            client = socket.create_connection(('127.0.0.1',51822),timeout=4)
            break
        except ConnectionRefusedError:
            time.sleep(.2)
    with client:
        client.sendall(b'x')
        peer,_ = server.accept()
        with peer:
            peer.settimeout(4)
            assert peer.recv(1)==b'x'
            seq=0
            while True:
                seq+=1
                msg=seq.to_bytes(8,'big')
                client.sendall(msg)
                assert peer.recv(8,socket.MSG_WAITALL)==msg
                peer.sendall(msg)
                assert client.recv(8,socket.MSG_WAITALL)==msg
                Path('/run/seq.tmp').write_text(str(seq))
                Path('/run/seq.tmp').replace('/run/seq')
                time.sleep(.2)
PY
systemd-run --unit=hy2-stream /usr/bin/python3 /run/stream.py
for i in {1..50};do
 if test -s /run/seq; then break;fi
 sleep .2
done
test -s /run/seq
systemctl show -p MainPID --value hysteria-server hy2-client hy2-stream >/run/hy2.pid
sha256sum /etc/hysteria/* /usr/local/bin/hysteria >/run/hy2.sha256
