"""Consolidate legacy response files. Prune only verified identical copies."""

from concurrent.futures import ThreadPoolExecutor
import os
import sqlite3
import re
import sys
import time
from pathlib import Path

root = Path(".locomo").resolve()
if root != Path.cwd().resolve() / ".locomo" or not Path("cmd/locomo/main.go").is_file():
    raise ValueError(root)
db = sqlite3.connect(root / "responses.sqlite", timeout=30)
db.execute("PRAGMA journal_mode=WAL")
db.execute(
    "CREATE TABLE IF NOT EXISTS responses (key TEXT PRIMARY KEY, value BLOB NOT NULL) WITHOUT ROWID"
)
prune = "--prune" in sys.argv
n = skipped = 0
with os.scandir(root) as items:
    paths = [
        Path(e.path)
        for e in items
        if re.fullmatch("[a-f0-9]{64}[.]json", e.name)
        and e.is_file(follow_symlinks=False)
    ]
if prune:
    if db.execute("pragma integrity_check").fetchone() != ("ok",):
        raise RuntimeError("cache integrity check failed")
    snapshot = dict(db.execute("SELECT key,value FROM responses"))

    def remove_verified(group):
        removed = 0
        for p in group:
            expected = snapshot.get(p.stem)
            if not expected or p.parent != root or p.is_symlink():
                continue
            before = p.stat()
            if before.st_mtime > time.time() - 120 or p.read_bytes() != expected:
                continue
            after = p.stat()
            if (
                not os.path.samestat(before, after)
                or before.st_mtime_ns != after.st_mtime_ns
                or before.st_size != after.st_size
            ):
                continue
            p.unlink()
            removed += 1
        return removed

    with ThreadPoolExecutor(6) as pool:
        for start in range(0, len(paths), 30000):
            chunk = paths[start : start + 30000]
            n += sum(pool.map(remove_verified, [chunk[i::6] for i in range(6)]))
            print("removed", n, flush=True)
    print("skipped", len(paths) - n)
    db.close()
    sys.exit()
for p in paths:
    if p.is_symlink() or p.parent != root:
        raise ValueError(p)
    content = p.read_bytes()
    if not content:
        skipped += 1
        continue
    db.execute("insert or ignore into responses values (?,?)", (p.stem, content))
    if db.execute("select value from responses where key=?", (p.stem,)).fetchone() != (
        content,
    ):
        skipped += 1
        continue
    n += 1
    if n % 2000 == 0:
        db.commit()
db.commit()
print(
    "verified",
    n,
    "skipped",
    skipped,
    "rows",
    db.execute("select count(*) from responses").fetchone(),
    db.execute("pragma integrity_check").fetchone(),
)
db.close()
