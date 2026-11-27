"""Fixture rollup invariants, without Docker."""
import json
from pathlib import Path
import runpy
import sqlite3
import unittest
import uuid
from unittest.mock import patch

HERE = Path(__file__).resolve().parent

class FixtureTest(unittest.TestCase):
    def test_settle_is_idempotent_and_preserves_connection_union(self):
        db = sqlite3.connect(":memory:")
        self.addCleanup(db.close)
        db.executescript("""
            create table connections(id blob, user_id blob);
            create table usage_records(connection_id blob,node_instance_id blob,from_ms integer,rx_bytes integer,tx_bytes integer,aggregated boolean);
            create table connection_usage_totals(updated_at_ms integer);
            insert into connection_usage_totals values(90000000);
        """)
        for table in ("traffic_hourly", "traffic_daily"):
            db.execute(f"create table {table}(user_id blob,node_instance_id blob,bucket_start_ms integer,bucket_end_ms integer,rx_bytes integer,tx_bytes integer,connections_json text,aggregated boolean,unique(bucket_start_ms,user_id,node_instance_id))")
        conn, user, node, old = [uuid.uuid4() for _ in range(4)]
        db.execute("insert into connections values(?,?)", (conn.bytes, user.bytes))
        db.executemany("insert into usage_records values(?,?,?,?,?,false)", [(conn.bytes,node.bytes,86400000,10,20)] * 2)
        db.execute("insert into traffic_daily values(?,?,?,?,?,?,?,false)", (user.bytes,node.bytes,86400000,172800000,3,4,json.dumps([str(old)])))
        db.commit()
        with patch("sqlite3.connect", return_value=db), patch.object(Path, "is_file", return_value=True):
            for _ in range(2):
                runpy.run_path(str(HERE / "settle.py"), run_name="__main__")
        self.assertEqual(db.execute("select rx_bytes,tx_bytes,connections_json,aggregated from traffic_hourly").fetchone(),
                         (20,40,json.dumps([str(conn)]),1))
        self.assertEqual(db.execute("select rx_bytes,tx_bytes,connections_json,aggregated from traffic_daily").fetchone(),
                         (23,44,json.dumps(sorted([str(conn),str(old)])),0))

if __name__ == "__main__":
    unittest.main()
