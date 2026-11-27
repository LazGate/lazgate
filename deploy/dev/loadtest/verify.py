#!/usr/bin/env python3
"""Verify received accounting independently of agent ACK completion."""
import argparse
import json
import sqlite3

p = argparse.ArgumentParser(description=__doc__)
p.add_argument("--observations", type=int)
p.add_argument("--protocols", type=int, default=3)
args = p.parse_args()
db = sqlite3.connect("file:/lab/server/laz.db?mode=ro", uri=True)
totals = list(db.execute("select coalesce(sum(rx_bytes),0),coalesce(sum(tx_bytes),0) from connection_usage_totals").fetchone())
counts = dict(db.execute("select c.protocol,count(*) from usage_records r join connections c on c.id=r.connection_id group by c.protocol"))
if args.observations is not None:
    expected = args.observations * 150 * args.protocols
    assert totals == [expected * 65536, expected * 1048576], (totals, expected)
    assert len(counts) == args.protocols, counts
    assert all(n == args.observations * 150 for n in counts.values()), counts
else:
    assert all(counts.get(k, 0) > 0 for k in ("hysteria2", "amneziawg", "masque")), counts
assert not db.execute("pragma foreign_key_check").fetchall()
print(json.dumps({"totals_rx_tx": totals, "records_by_protocol": counts}))
