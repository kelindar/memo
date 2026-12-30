"""Audit paired LongMemEval-S scores and packet quality for the rank-three experiment."""

from collections import Counter, defaultdict
from pathlib import Path
import json
import sys
import re
import tiktoken

variant = sys.argv[1] if len(sys.argv) > 1 else "top3"
assert variant in ("top3", "length", "average", "volume")
pack_file = "lme-pack-00.jsonl" if variant == "top3" else "role-pack-00.jsonl"
root = Path(".locomo/assoc")


def read(path):
    return list(map(json.loads, path.read_bytes().splitlines()))


def batches(prefix):
    return [r for i in range(1, 21) for r in read(root / f"{prefix}-{i:02d}.jsonl")]


old = batches("../long")
new = batches("scored-" + variant)
frozen = json.loads((root / f"{variant}-input.json").read_bytes())
packed = read(root / pack_file)
assert len(old) == len(new) == len({r["question_id"] for r in new}) == 500
enc = tiktoken.get_encoding("o200k_base")
stats = defaultdict(Counter)
tokens = [0, 0]
for q, a, b, p, f in zip(
    json.loads((root.parent / "lme.json").read_bytes()),
    old,
    new,
    packed,
    frozen,
    strict=True,
):
    k = q["question_id"]
    assert all(r["question_id"] == k for r in (a, b, p, f))
    assert b["evidence"] == f["Packet"] and 0 < len(b["evidence"].encode()) <= 8192
    assert b["hypothesis"].strip() and isinstance(b["correct"], bool)
    for i, r in enumerate((a, b)):
        tokens[i] += len(enc.encode_ordinary(r["evidence"]))
    kind = q["question_type"]
    labels = ["all", kind]
    if "_abs" in k:
        labels.append("abstention")
    else:
        labels.append("answerable")
        if kind in ("multi-session", "temporal-reasoning"):
            labels.append("target")
        turns = {
            f"{i}-{j}": t["content"].strip()
            for i, h in enumerate(q["haystack_sessions"])
            for j, t in enumerate(h)
            if t.get("has_answer")
        }
        packets = json.loads(p["evidence"])

        def full(name):
            return all(
                any(m["ID"] == id and m["Text"].strip() == t for m in packets[name])
                for id, t in turns.items()
            )

        change = int(full(variant)) - int(full("control"))
        labels.append(f"coverage {change:+}")
        if "target" in labels and change == 1:
            labels.append("target improved")
    for label in labels:
        stats[label].update(
            n=1,
            old=int(a["correct"]),
            new=int(b["correct"]),
            gain=int(b["correct"] and not a["correct"]),
            loss=int(a["correct"] and not b["correct"]),
            changed=int(a["evidence"] != b["evidence"]),
        )
for label, s in stats.items():
    print(label, *[s[k] for k in ("n", "old", "new", "gain", "loss", "changed")])
print(
    "tokens",
    [t / 500 for t in tokens],
    "max bytes",
    max(len(r["evidence"].encode()) for r in new),
)
cost = Counter()
calls = Counter()
for path in root.glob(variant + "-*.log"):
    text = path.read_text()
    cost[path.stem.split("_")[0]] += float(re.search(r"Accounted \$([0-9.]+)", text)[1])
    calls["_" in path.stem] += int(re.search(r"luna calls=(\d+)", text)[1])
assert len(cost) == 20 and max(cost.values()) < 0.10
print("calls", calls, "total", sum(cost.values()), "peak", max(cost.values()))
