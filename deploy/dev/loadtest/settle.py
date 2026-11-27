#!/usr/bin/env python3
"""Finish fixture-only pending current-day data without benchmarking it as live load."""
import json
import sqlite3
import uuid
from pathlib import Path
root=Path("/lab")
assert (root/"server/.ready").is_file()
db=sqlite3.connect(root/"server/laz.db")
# JSON cannot hold SQLite BLOBs; rollup connection sets use canonical UUID text.
db.create_function("uuid_text",1,lambda value: str(uuid.UUID(bytes=value)))
rows=db.execute("select c.user_id,r.node_instance_id,(r.from_ms/3600000)*3600000,sum(r.rx_bytes),sum(r.tx_bytes),json_group_array(distinct uuid_text(r.connection_id)) from usage_records r join connections c on c.id=r.connection_id where r.aggregated=false group by c.user_id,r.node_instance_id,(r.from_ms/3600000)").fetchall()
# Seeding may cross an hour/day boundary. Totals contain the seed's end,
# not the wall clock when this follow-up script happens to run.
end=db.execute("select max(updated_at_ms) from connection_usage_totals").fetchone()[0]
assert end and end % 3600000 == 0, "expected seeded hourly boundary"
day=end//86400000*86400000
assert all(at>=end-3600000 for _,_,at,_,_,_ in rows), "only the fixture's last hour may be settled"
for user,node,at,rx,tx,ids in rows:
    buckets=[("traffic_hourly",at,at+3600000,True)]
    # At midnight seed.py already included this hour in the closed daily bucket.
    if at>=day:
        buckets.append(("traffic_daily",day,day+86400000,False))
    for table,start,finish,aggregated in buckets:
        old=db.execute(f"select connections_json from {table} where user_id=? and node_instance_id=? and bucket_start_ms=?",(user,node,start)).fetchone()
        merged=sorted(set(json.loads(ids)) | (set(json.loads(old[0])) if old else set()))
        db.execute(f"insert into {table} values(?,?,?,?,?,?,?,?) on conflict(bucket_start_ms,user_id,node_instance_id) do update set rx_bytes=rx_bytes+excluded.rx_bytes,tx_bytes=tx_bytes+excluded.tx_bytes,connections_json=excluded.connections_json",(user,node,start,finish,rx,tx,json.dumps(merged),aggregated))
db.execute("update usage_records set aggregated=true where aggregated=false")
db.commit()
db.execute("pragma wal_checkpoint(truncate)")
print("settled fixture groups",len(rows),flush=True)
