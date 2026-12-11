"""Parse bounded packet headers for on-host path verification."""
import hashlib
import ipaddress
import struct


def packet(data):
    if not data:
        return
    version = data[0] >> 4
    if version == 4 and len(data) >= 20:
        protocol, source, dest = data[9], data[12:16], data[16:20]
        offset = (data[0] & 15) * 4
        if offset < 20 or int.from_bytes(data[6:8], 'big') & 0x1fff:
            return
    elif version == 6 and len(data) >= 40:
        protocol, source, dest, offset = data[6], data[8:24], data[24:40], 40
        while protocol in (0, 43, 44, 51, 60):
            if offset + 8 > len(data):
                return
            following, length = data[offset:offset+2]
            if protocol == 44:
                if int.from_bytes(data[offset+2:offset+4], 'big') & 0xfff8:
                    return
                offset += 8
            elif protocol == 51:
                offset += (length + 2) * 4
            else:
                offset += (length + 1) * 8
            protocol = following
    else:
        return
    segment = data[offset:]
    if protocol == 6 and len(segment) >= 20:
        if segment[13] & 4:  # A TCP reset does not establish a working exchange.
            return
        sport, dport = struct.unpack_from('!HH', segment)
        signature = segment[4:12] + segment[13:14]  # Sequence, acknowledgement and flags survive NAT.
    elif protocol == 17 and len(segment) >= 8:
        sport, dport = struct.unpack_from('!HH', segment)
        signature = segment[4:6] + hashlib.blake2s(segment[8:24], digest_size=8).digest()
    elif protocol in (1, 58) and len(segment) >= 8 and segment[0] in ((0, 8) if protocol == 1 else (128, 129)):
        sport = dport = 0
        signature = segment[:2] + segment[6:8] + segment[8:16]
    else:
        return
    hop_limit = data[8] if version == 4 else data[7]
    return version, protocol, ipaddress.ip_address(source), ipaddress.ip_address(dest), sport, dport, signature, hop_limit
