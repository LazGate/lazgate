#!/usr/bin/env python3
"""Synthetic dashboard fixtures for the disposable SQLite lab only."""
import argparse
import datetime as dt
import math
import hashlib
from pathlib import Path
import random
import sqlite3
import time
import uuid

PREFIX = "demo-telemetry-"
HOUR = 3_600_000
DAY = 24 * HOUR
PROTOCOLS = [("native_hysteria", "hysteria2", "FI"), ("native_amneziawg", "amneziawg", "NL"), ("native_masque", "masque", "DE")]


def fixture_id(label):
    return uuid.uuid5(uuid.NAMESPACE_URL, "lazgate-test:" + label).bytes


def typed_values(values):
    return {key: fixture_id(value) if isinstance(value, str) and (key == "id" or key.endswith("_id")) and key != "native_auth_id" else value
            for key, value in values.items()}


def stamp(ms):
    return dt.datetime.fromtimestamp(ms / 1000, dt.timezone.utc).isoformat(timespec="milliseconds").replace("+00:00", "Z")


def insert(db, table, **values):
    values = typed_values(values)
    db.execute(f"INSERT INTO {table} ({','.join(values)}) VALUES ({','.join('?' for _ in values)})", tuple(values.values()))


def clear_telemetry(db):
    for i in range(len(PROTOCOLS)):
        iid = fixture_id(f"{PREFIX}instance-{i}")
        for table in ("traffic_hourly", "traffic_daily", "traffic_monthly", "node_online_connections", "usage_records", "node_status_intervals", "node_runtime", "vpn_state_intervals"):
            db.execute(f"DELETE FROM {table} WHERE node_instance_id=?", (iid,))
        db.execute("DELETE FROM connection_usage_totals WHERE connection_id IN (SELECT id FROM connections WHERE node_id=?)", (fixture_id(f"{PREFIX}node-{i}"),))


def clear(db):
    # Explicit removal still refuses to delete fixtures with externally attached data.
    clear_telemetry(db)
    for table, key in [
        ("connections", "node_id"),
        ("hysteria2_node_configs", "node_id"), ("amneziawg_node_configs", "node_id"), ("masque_node_configs", "node_id"),
        ("agent_installations", "node_instance_id"), ("node_instances", "node_id"),
        ("nodes", "id"),
    ]:
        for i in range(len(PROTOCOLS)):
            part = "instance" if key == "node_instance_id" else "node"
            db.execute(f"DELETE FROM {table} WHERE {key}=?", (fixture_id(f"{PREFIX}{part}-{i}"),))
    for i in range(20):
        db.execute("DELETE FROM users WHERE id=?", (fixture_id(f"{PREFIX}user-{i}"),))


def ensure_fixture(db, table, key="id", **values):
    values = typed_values(values)
    if db.execute(f"SELECT 1 FROM {table} WHERE {key}=?", (values[key],)).fetchone() is None:
        insert(db, table, **values)


def refresh(db, now):
    for i in range(len(PROTOCOLS)):
        aid, iid = fixture_id(f"{PREFIX}agent-{i}"), fixture_id(f"{PREFIX}instance-{i}")
        db.execute("UPDATE node_runtime SET last_heartbeat_at=?,updated_at=? WHERE agent_installation_id=?", (stamp(now), stamp(now), aid))
        db.execute("UPDATE node_online_connections SET last_seen_at=?,received_at_ms=? WHERE node_instance_id=?", (stamp(now), now, iid))


def generate(db, days, users, seed, now):
    rng = random.Random(seed)
    end = now // HOUR * HOUR
    start = end - days * DAY
    created = stamp(start)
    clear_telemetry(db)
    for u in range(users):
        ensure_fixture(db, "users", id=f"{PREFIX}user-{u}", username=f"demo-user-{u+1:02}",
               display_name=f"Demo User {u+1:02}", status="active", created_at=created, updated_at=created)
    reports = outages = 0
    for i, (kind, protocol, region) in enumerate(PROTOCOLS):
        nid, iid, aid = (f"{PREFIX}{part}-{i}" for part in ("node", "instance", "agent"))
        ensure_fixture(db, "nodes", id=nid, name=f"demo-{protocol}", type=kind, region=region,
               status="active", created_at=created, updated_at=created)
        if protocol == "hysteria2":
            ensure_fixture(db, "hysteria2_node_configs", key="node_id", node_id=nid, endpoint_host="192.0.2.1", endpoint_port=443,
                   config_version_ms=start, created_at=created, updated_at=created)
        elif protocol == "masque":
            ensure_fixture(db, "masque_node_configs", key="node_id", node_id=nid, endpoint_host="demo-masque.example.com",
                   settings_encrypted="", outgoing_ipv6=0, client_ca_pem="", client_ca_key_encrypted="",
                   config_version_ms=start, created_at=created, updated_at=created)
        else:
            ensure_fixture(db, "amneziawg_node_configs", key="node_id", node_id=nid, endpoint_host="192.0.2.2",
                   endpoint_port=51820, listen_port=51820, server_ipv4="10.8.1.1",
                   client_ipv4_cidr="10.8.1.0/24", first_client_ipv4="10.8.1.2", last_client_ipv4="10.8.1.254",
                   dns="1.1.1.1", mtu=1376, persistent_keepalive=25, client_route_allowed_ips="0.0.0.0/0",
                   server_private_key_encrypted="", server_public_key="", jc=4, jmin=40, jmax=70,
                   s1=32, s2=48, s3=16, s4=16, h1="1", h2="2", h3="3", h4="4",
                   i1="", i2="", i3="", i4="", i5="", config_version_ms=start, created_at=created, updated_at=created)
        ensure_fixture(db, "node_instances", id=iid, node_id=nid, host="192.0.2." + str(i+1),
               status="active", created_at=created, updated_at=created, activated_at=created)
        ensure_fixture(db, "agent_installations", id=aid, node_instance_id=iid, agent_type=protocol,
               status="active", certificate_fingerprint_sha256=hashlib.sha256(aid.encode()).digest(), created_at=created, updated_at=created)
        insert(db, "node_runtime", agent_installation_id=aid, node_instance_id=iid,
               agent_status="online", service_status="active", agent_version="demo",
               protocol_version="synthetic", recent_message="Synthetic dashboard data; no VPN runtime",
               last_heartbeat_at=stamp(now), updated_at=stamp(now))
        offline = []
        cursor = start
        # One bounded outage each day, with short and long examples, including the last 24h.
        for d in range(days):
            begin = start + d * DAY + rng.randint(2, 17) * HOUR
            finish = begin + rng.choice([3, 12, 45, 90, 180]) * 60_000
            for status, left, right in [("online", cursor, begin), ("offline", begin, finish)]:
                insert(db, "node_status_intervals", id=f"{PREFIX}interval-{i}-{d}-{status}",
                       agent_installation_id=aid, node_instance_id=iid, status=status,
                       started_at_ms=left, ended_at_ms=right)
            cursor = finish
            offline.append((begin, finish))
            outages += 1
        insert(db, "node_status_intervals", id=f"{PREFIX}interval-{i}-current",
               agent_installation_id=aid, node_instance_id=iid, status="online", started_at_ms=cursor)
        for u in range(users):
            cid = f"{PREFIX}connection-{i}-{u}"
            ensure_fixture(db, "connections", id=cid, user_id=f"{PREFIX}user-{u}", node_id=nid,
                   name="Demo-Phone" if i == 0 else "Demo-Laptop", protocol=protocol,
                   desired_status="active", applied_status="active", desired_version_ms=start,
                   applied_version_ms=start, created_at=created, updated_at=created)
            rx_total = tx_total = 0
            for hour in range(days * 24):
                left, right = start + hour * HOUR, start + (hour + 1) * HOUR
                blocked = [(max(left, a), min(right, b)) for a, b in offline if a < right and b > left]
                spans, pos = [], left
                for a, b in blocked:
                    if a > pos:
                        spans.append((pos, a))
                    pos = b
                if pos < right:
                    spans.append((pos, right))
                for part, (a, b) in enumerate(spans):
                    activity = 1.1 + math.sin((hour % 24 - 10) * math.pi / 12)
                    tx = int((b-a)/HOUR * (u+1) * (i+1) * activity * rng.uniform(2, 12) * 1_048_576)
                    rx = int(tx * rng.uniform(0.08, 0.45))
                    insert(db, "usage_records", request_id=f"{PREFIX}usage-{i}-{u}-{hour}-{part}",
                           connection_id=cid, node_instance_id=iid, from_ms=a, to_ms=b,
                           received_at_ms=b, tx_bytes=tx, rx_bytes=rx)
                    rx_total += rx
                    tx_total += tx
                    reports += 1
            insert(db, "connection_usage_totals", connection_id=cid, tx_bytes=tx_total,
                   rx_bytes=rx_total, updated_at_ms=end)
            if u % 3 == i:
                insert(db, "node_online_connections", node_instance_id=iid,
                       native_auth_id=f"{PREFIX}native-{i}-{u}", connection_id=cid,
                       count=1 + u % 2, first_seen_at=stamp(now-300_000), last_seen_at=stamp(now), received_at_ms=now)
    return {"users": users, "nodes": len(PROTOCOLS), "connections": users*len(PROTOCOLS), "reports": reports, "outages": outages}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--db", type=Path, default=Path("/data/laz.db"))
    parser.add_argument("--days", type=int, default=30)
    parser.add_argument("--users", type=int, default=8)
    parser.add_argument("--seed", type=int, default=42)
    parser.add_argument("--clear", action="store_true")
    parser.add_argument("--watch", action="store_true", help="refresh synthetic online status every 20 seconds")
    args = parser.parse_args()
    if not 1 <= args.days <= 90 or not 1 <= args.users <= 20:
        parser.error("days must be 1..90 and users 1..20")
    if args.clear and args.watch:
        parser.error("--clear and --watch cannot be combined")
    marker = args.db.parent / ".ready"
    if not args.db.is_file() or not marker.is_file() or marker.read_text() != "lazgate-dev-v2\n":
        parser.error("refusing to write: expected an initialized disposable LazGate lab")
    with sqlite3.connect(args.db, timeout=30) as db:
        db.execute("PRAGMA foreign_keys=ON")
        with db:
            if args.clear:
                clear(db)
                print("Synthetic telemetry removed; other data preserved.")
                return
            print(generate(db, args.days, args.users, args.seed, time.time_ns() // 1_000_000), flush=True)
        print("Refresh the dashboard. Demo VPN connections are not usable.", flush=True)
        if not args.watch:
            print("Online statuses expire after 60s; history remains. Use --watch for live UI checks.")
            return
        try:
            while True:
                time.sleep(20)
                with db:
                    refresh(db, time.time_ns() // 1_000_000)
        except KeyboardInterrupt:
            print("Stopped. Demo nodes will become offline after 60s; history is retained.")


if __name__ == "__main__":
    main()
