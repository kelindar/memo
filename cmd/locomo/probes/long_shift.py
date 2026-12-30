"""Replay cached query ranks and validate the control before freezing 8 KiB packets."""

import json
import re
from pathlib import Path

root = Path(".locomo/assoc")


def lines(name):
    return map(json.loads, (root / name).read_bytes().splitlines())


def pack(q, hits, shift):
    named = set(re.findall(r"[^\W_]+", q["question"].lower())) & {"user", "assistant"}

    def turn(m):
        j, k = map(int, m["ID"].split("-"))
        t = q["haystack_sessions"][j][k]
        return q["haystack_dates"][j], k, t["role"], t["content"], m["Chunk"]

    ranked = list(map(turn, hits))

    def priority(pair):
        n, m = pair
        return n + 32 * int(shift and n >= 3 and len(m[3].encode()) > 512)

    remaining = 8192
    days = set()
    selected = []
    for i, (_, m) in enumerate(sorted(enumerate(ranked), key=priority)):
        date, k, role, text, chunk = m
        day = date[:10].replace("/", "-")
        full = (i < 8 or i < 24 and role in named) if named else i < 16
        if not full or i >= 3 and len(text.encode()) > 512:
            text = chunk
        line = f"{role}: {text}\n"
        cost = len(line.encode()) + 13 * (day not in days)
        if cost <= remaining:
            remaining -= cost
            days.add(day)
            selected.append((date, k, day, line))
        if remaining < 5:
            break
    out = prev = ""
    for _, _, day, line in sorted(selected, key=lambda m: m[:2]):
        if day != prev:
            out += f"[{day}]\n"
            prev = day
        out += line
    assert 0 < len(out.encode()) == 8192 - remaining
    return out


base = json.loads((root / "length-input.json").read_bytes())
qs = json.loads((root.parent / "lme.json").read_bytes())
assert len(base) == 500
shifted = []
for q, row, rank, r in zip(
    qs, base, lines("audit-rank-00.jsonl"), lines("adopted-00.jsonl"), strict=True
):
    assert (
        q["question_id"]
        == row["question_id"]
        == rank["question_id"]
        == r["question_id"]
    )
    hits = json.loads(rank["evidence"])
    if isinstance(hits[0], list):
        hits = hits[0]  # Earlier audit exports included two rankings.
    assert pack(q, hits, False) == row["Packet"] == r["evidence"]
    shifted.append(dict(row, Packet=pack(q, hits, True)))
print("Changed", sum(a != b for a, b in zip(base, shifted)))
for v, data in [("shift", shifted), ("inference", base), ("joint", shifted)]:
    (root / f"{v}-input.json").write_text(json.dumps(data))
