import importlib.util
from pathlib import Path
import sqlite3
import re
import hashlib
import uuid
import unittest

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("seed", Path(__file__).with_name("seed-telemetry.py"))
seed = importlib.util.module_from_spec(spec)
spec.loader.exec_module(seed)


def sqlite_migration(raw):
    def render(match):
        kind, value = match.groups()
        if kind == "uuidLiteral":
            return "X'" + uuid.UUID(value).hex + "'"
        size = 16 if kind == "uuid" else 32
        return f'BLOB CHECK ("{value}" IS NULL OR (typeof("{value}") = \'blob\' AND length("{value}") = {size}))'
    return re.sub(r'\{\{\s*(uuid|binary32|uuidLiteral)\s+"([^"]+)"\s*\}\}', render, raw)


class TelemetryTest(unittest.TestCase):
    def setUp(self):
        self.db = sqlite3.connect(":memory:")
        self.addCleanup(self.db.close)
        self.db.execute("PRAGMA foreign_keys=ON")
        for migration in sorted((ROOT / "internal/server/storage/migrations/sql").glob("*.sql")):
            self.db.executescript(sqlite_migration(migration.read_text().split("-- +goose Down")[0]))
        seed.insert(self.db, "users", id="real-user", username="real", status="active", created_at="2026-01-01T00:00:00Z", updated_at="2026-01-01T00:00:00Z")
        self.db.commit()
        self.now = 1_800_000_000_000

    def test_history_totals_and_no_traffic_during_downtime(self):
        with self.db:
            result = seed.generate(self.db, 7, 4, 42, self.now)
        self.assertEqual(result["outages"], 21)
        self.assertEqual(result["connections"], 12)
        self.assertFalse(list(self.db.execute("PRAGMA foreign_key_check")))
        self.assertEqual(self.db.execute("SELECT count(*) FROM usage_records r JOIN node_status_intervals s ON r.node_instance_id=s.node_instance_id WHERE s.status='offline' AND r.from_ms<s.ended_at_ms AND r.to_ms>s.started_at_ms").fetchone()[0], 0)
        for cid, tx, rx in self.db.execute("SELECT connection_id,tx_bytes,rx_bytes FROM connection_usage_totals"):
            self.assertEqual((tx, rx), self.db.execute("SELECT sum(tx_bytes),sum(rx_bytes) FROM usage_records WHERE connection_id=?", (cid,)).fetchone())
        for iid, in self.db.execute("SELECT id FROM node_instances"):
            spans = list(self.db.execute("SELECT started_at_ms,ended_at_ms FROM node_status_intervals WHERE node_instance_id=? ORDER BY started_at_ms", (iid,)))
            for previous, current in zip(spans, spans[1:]):
                self.assertEqual(previous[1], current[0])
            self.assertIsNone(spans[-1][1])

    def test_repeat_clear_and_refresh(self):
        with self.db:
            first = seed.generate(self.db, 2, 3, 7, self.now)
        totals = list(self.db.execute("SELECT * FROM connection_usage_totals ORDER BY connection_id"))
        with self.db:
            self.assertEqual(first, seed.generate(self.db, 2, 3, 7, self.now))
            seed.refresh(self.db, self.now + 20_000)
        self.assertEqual(totals, list(self.db.execute("SELECT * FROM connection_usage_totals ORDER BY connection_id")))
        self.assertEqual(self.db.execute("SELECT count(*) FROM node_runtime WHERE last_heartbeat_at=?", (seed.stamp(self.now + 20_000),)).fetchone()[0], 3)
        with self.db:
            seed.clear(self.db)
            seed.clear(self.db)
        self.assertEqual(list(self.db.execute("SELECT id FROM users")), [(seed.fixture_id("real-user"),)])
        for table in ("nodes", "node_instances", "agent_installations", "connections", "usage_records", "connection_usage_totals", "node_runtime", "node_online_connections", "node_status_intervals"):
            self.assertEqual(self.db.execute(f"SELECT count(*) FROM {table}").fetchone()[0], 0)

    def test_failed_cleanup_rolls_back(self):
        with self.db:
            seed.generate(self.db, 1, 1, 1, self.now)
            seed.insert(self.db, "user_portal_tokens", id="external-token", user_id=seed.PREFIX+"user-0", token_encrypted="", token_hash=hashlib.sha256(b"external").digest(), status="active", created_at="", updated_at="")
        count = self.db.execute("SELECT count(*) FROM usage_records").fetchone()[0]
        with self.assertRaises(sqlite3.IntegrityError):
            with self.db:
                seed.clear(self.db)
        self.assertEqual(count, self.db.execute("SELECT count(*) FROM usage_records").fetchone()[0])

    def test_regenerate_preserves_portal_links_and_activity(self):
        with self.db:
            seed.generate(self.db, 1, 1, 1, self.now)
            seed.insert(self.db, "user_portal_tokens", id="portal", user_id=seed.PREFIX+"user-0", token_encrypted="secret", token_hash=hashlib.sha256(b"hash").digest(), status="active", created_at="", updated_at="")
            seed.insert(self.db, "user_activity", user_id=seed.PREFIX+"user-0", last_seen_ms=self.now)
        with self.db:
            seed.generate(self.db, 2, 1, 1, self.now)
        self.assertEqual(self.db.execute("SELECT token_encrypted FROM user_portal_tokens WHERE id=?", (seed.fixture_id("portal"),)).fetchone(), ("secret",))
        self.assertEqual(self.db.execute("SELECT last_seen_ms FROM user_activity").fetchone(), (self.now,))
        self.assertFalse(list(self.db.execute("PRAGMA foreign_key_check")))


if __name__ == "__main__":
    unittest.main()
