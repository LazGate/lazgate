#!/usr/bin/env python3
"""Inspect a stopped disposable agent volume mounted at /state."""
import json
import pathlib
import sqlite3

root = pathlib.Path("/state")
result = {"files": {p.name: p.stat().st_size for p in root.glob("*.db*")}, "databases": {}}
for name in ("state.db", "transport.db"):
    db = sqlite3.connect(f"file:{root / name}?mode=ro", uri=True)
    page_size = db.execute("pragma page_size").fetchone()[0]
    pages = db.execute("pragma page_count").fetchone()[0]
    free = db.execute("pragma freelist_count").fetchone()[0]
    tables = [r[0] for r in db.execute("select name from sqlite_master where type='table'")]
    result["databases"][name] = {
        "allocated_bytes": pages * page_size,
        "free_bytes": free * page_size,
        "rows": {table: db.execute('select count(*) from "' + table.replace('"', '""') + '"').fetchone()[0] for table in tables},
    }
    db.close()
print(json.dumps(result))
