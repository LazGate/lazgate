"""Isolated TCP/UDP/DNS target; replies identify the real network peer."""
import http.server
import socket
import struct
import threading

class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        body = self.client_address[0].encode()
        self.send_response(200)
        self.end_headers()
        self.wfile.write(body)
    def log_message(self, *args):
        pass

def udp():
    sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    sock.bind(('0.0.0.0', 9090))
    while True:
        data, peer = sock.recvfrom(4096)
        sock.sendto(peer[0].encode() + b':' + data, peer)

def dns():
    sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    sock.bind(('0.0.0.0', 53))
    while True:
        data, peer = sock.recvfrom(4096)
        offset = 12
        labels = []
        while data[offset]:
            labels.append(data[offset+1:offset+1+data[offset]].decode())
            offset += data[offset] + 1
        offset += 1
        kind = struct.unpack('!H', data[offset:offset+2])[0]
        question = data[12:offset+4]
        answer = b''
        if kind == 1:
            answer = b'\xc0\x0c' + struct.pack('!HHIH', 1, 1, 60, 4) + socket.inet_aton({'hy2.test':'198.19.0.2','ip-first.test':'198.19.0.6','dns.google':'8.8.8.8','cloudflare-dns.com':'1.1.1.1'}.get('.'.join(labels),'198.19.0.5'))
        packet = data[:2] + struct.pack('!HHHHH', 0x8180, 1, bool(answer), 0, 0) + question + answer
        sock.sendto(packet, peer)

threading.Thread(target=udp, daemon=True).start()
threading.Thread(target=dns, daemon=True).start()
http.server.HTTPServer(('0.0.0.0', 8080), Handler).serve_forever()
