#!/usr/bin/env python3
"""Read-only page allocation report; run outside timed load phases."""
import json
import sqlite3
from pathlib import Path
root=Path("/lab")
db=sqlite3.connect("file:/lab/server/laz.db?mode=ro",uri=True)
sizes=db.execute("select name,sum(pgsize),sum(payload),count(*) from dbstat group by name order by sum(pgsize) desc").fetchall()
result={"objects":[{"name":name,"bytes":size,"payload_bytes":payload,"pages":pages} for name,size,payload,pages in sizes],
        "page_count":db.execute("pragma page_count").fetchone()[0],
        "page_size":db.execute("pragma page_size").fetchone()[0],
        "freelist_count":db.execute("pragma freelist_count").fetchone()[0],
        "files":{p.name:p.stat().st_size for p in (root/"server").iterdir() if p.is_file()}}
(root/"disk-result.json").write_text(json.dumps(result,indent=2))
print(json.dumps(result),flush=True)
