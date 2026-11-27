#!/usr/bin/env python3
"""Seed the retained shape of 60 days of 30-second reports; isolated fixture only."""
import collections
import datetime as dt
import json
import random
import sqlite3
import time
import uuid
from pathlib import Path

root = Path("/lab")
assert (root / "server/.ready").read_text() == "lazgate-dev-v2\n"
connections = json.loads((root / "connections.json").read_text())
assert len(connections) == 300
db = sqlite3.connect(root / "server/laz.db")
db.execute("pragma journal_mode=wal")
db.execute("pragma synchronous=normal")
db.execute("pragma foreign_keys=on")
assert db.execute("select count(*) from usage_records").fetchone()[0] == 0
nodes = {str(uuid.UUID(bytes=r[0])): (r[1], r[2]) for r in db.execute("select i.node_id,i.id,a.id from node_instances i join agent_installations a on a.node_instance_id=i.id")}
hour = 3600000
day = 24 * hour
end = int(time.time() * 1000) // hour * hour
start = end - 60 * day
rng = random.Random(481)
timings = [(rng.randint(20, 60), rng.randint(0, 79)) for _ in connections]
def active(c, tick):
    duration, phase = timings[c]
    return (tick + phase) % (duration + 20) < duration
def prefix(t, duration):
    return (t // (duration + 20)) * duration + min(t % (duration + 20), duration)
def count(c, tick):
    duration, phase = timings[c]
    return prefix(tick + phase + 120, duration) - prefix(tick + phase, duration)
rx_unit, tx_unit = 65536, 1048576
daily = {}
monthly = {}
totals = collections.Counter()
rows = 0
represented = 0
started = time.monotonic()
db.execute("insert into telemetry_settings(id,timezone) values(1,'UTC') on conflict(id) do nothing")
created = dt.datetime.fromtimestamp(start / 1000, dt.timezone.utc).isoformat()
db.execute("update users set created_at=?", (created,))
db.execute("update nodes set created_at=?", (created,))
db.execute("update connections set created_at=?, applied_status='active', applied_version_ms=desired_version_ms", (created,))
db.commit()
for h in range(60 * 24):
    at = start + h * hour
    hour_groups = {}
    raw = []
    for c, conn in enumerate(connections):
        n = count(c, h * 120)
        represented += n
        totals[conn["ID"]] += n
        instance = nodes[conn["Node"]][0]
        key = (uuid.UUID(conn["User"]).bytes, instance)
        value = hour_groups.setdefault(key, [0, set()])
        value[0] += n
        if n: value[1].add(conn["ID"])
        if at >= end - 14 * day:
            for step in range(120):
                if not active(c, h * 120 + step): continue
                t = at + step * 30000
                # All records from the same node/observation share the receipt.
                request = uuid.uuid5(uuid.UUID(bytes=instance), f"seed-{t}").bytes
                raw.append((request, uuid.UUID(conn["ID"]).bytes, instance, t, t + 30000, t + 30000, tx_unit, rx_unit, h < 60 * 24 - 1))
    db.executemany("insert into usage_records(request_id,connection_id,node_instance_id,from_ms,to_ms,received_at_ms,tx_bytes,rx_bytes,aggregated) values(?,?,?,?,?,?,?,?,?)", raw)
    rows += len(raw)
    for (user, instance), (n, ids) in hour_groups.items():
        day_start = at // day * day
        stamp = dt.datetime.fromtimestamp(at / 1000, dt.timezone.utc)
        month = int(stamp.replace(day=1, hour=0).timestamp() * 1000)
        dk = (day_start, user, instance)
        mk = (month, user, instance)
        dv = daily.setdefault(dk, [0, set()]); dv[0] += n; dv[1].update(ids)
        mv = monthly.setdefault(mk, [0, set()]); mv[0] += n; mv[1].update(ids)
        if at + hour > end - 30 * day and h < 60 * 24 - 1:
            db.execute("insert into traffic_hourly values(?,?,?,?,?,?,?,?)", (user,instance,at,at+hour,n*rx_unit,n*tx_unit,json.dumps(sorted(ids)),(at+hour)%day==0 or at//day < (end-hour)//day))
    db.commit()
    if h % 120 == 119:
        print(json.dumps({"hours":h+1,"raw_rows":rows,"elapsed_s":round(time.monotonic()-started,1)}), flush=True)
for (at,user,instance),(n,ids) in daily.items():
    if at + day > end - 30 * day and at + day <= end:
        stamp = dt.datetime.fromtimestamp(at / 1000, dt.timezone.utc)
        following = (stamp.replace(day=28) + dt.timedelta(days=4)).replace(day=1)
        closed = int(following.timestamp()*1000) <= end
        db.execute("insert into traffic_daily values(?,?,?,?,?,?,?,?)",(user,instance,at,at+day,n*rx_unit,n*tx_unit,json.dumps(sorted(ids)),closed))
for (at,user,instance),(n,ids) in monthly.items():
    stamp = dt.datetime.fromtimestamp(at/1000,dt.timezone.utc)
    finish = int(((stamp.replace(day=28)+dt.timedelta(days=4)).replace(day=1)).timestamp()*1000)
    if finish <= end:
        db.execute("insert into traffic_monthly values(?,?,?,?,?,?,?)",(user,instance,at,finish,n*rx_unit,n*tx_unit,json.dumps(sorted(ids))))
for cid,n in totals.items():
    db.execute("insert into connection_usage_totals values(?,?,?,?)",(uuid.UUID(cid).bytes,n*tx_unit,n*rx_unit,end))
for node,(instance,installation) in nodes.items():
    for minute in range(30*24*60):
        at = end - 30 * day + minute * 60000
        status = "failed" if minute % (24*60) in range(720,730) else "active"
        db.execute("insert into vpn_state_intervals values(?,?,?,?,?,?)",(uuid.uuid5(uuid.UUID(bytes=instance), f"vpn-{minute}").bytes,installation,instance,status,at,at+60000))
    db.execute("insert into node_status_intervals values(?,?,?,?,?,?)",(uuid.uuid5(uuid.UUID(bytes=instance), "node").bytes,installation,instance,"online",end-30*day,None))
db.commit()
db.execute("analyze")
db.execute("pragma wal_checkpoint(truncate)")
counts = {table: db.execute(f"select count(*) from {table}").fetchone()[0] for table in ["usage_records","traffic_hourly","traffic_daily","traffic_monthly","vpn_state_intervals"]}
summary = {"represented_rows":represented,"average_active":represented/(60*24*120),"retained":counts,"db_bytes":(root/"server/laz.db").stat().st_size,"seed_seconds":time.monotonic()-started}
(root/"seed-result.json").write_text(json.dumps(summary,indent=2))
print(json.dumps(summary),flush=True)
