"""Compare original annotated turn coverage, checking the replay against stored prompts."""

import json
import sys
from collections import Counter, defaultdict
from pathlib import Path

variant = sys.argv[1] if len(sys.argv) > 1 else "top3"
assert variant in ("top3", "length", "average", "volume")
pack_file = "lme-pack-00.jsonl" if variant == "top3" else "role-pack-00.jsonl"
root = Path(".locomo")


def indexed(paths):
    return {
        r["question_id"]: r
        for p in paths
        for r in map(json.loads, p.read_bytes().splitlines())
    }


baseline = indexed(root / f"long-{i:02d}.jsonl" for i in range(1, 21))
packed = indexed([root / "assoc" / pack_file])
assert len(baseline) == len(packed) == 500
stats = defaultdict(Counter)
frozen = []
for q in json.loads((root / "lme.json").read_bytes()):
    k = q["question_id"]
    kind = q["question_type"]
    turns = {
        f"{i}-{j}": t
        for i, h in enumerate(q["haystack_sessions"])
        for j, t in enumerate(h)
        if t.get("has_answer")
    }
    packets = json.loads(packed[k]["evidence"])

    def render(ms):
        day = ""
        text = ""
        for m in ms:
            if day != m["At"][:10]:
                day = m["At"][:10]
                text += f"[{day}]\n"
            text += m["Speaker"] + ": " + m["Text"] + "\n"
        return text

    assert render(packets["control"]) == baseline[k]["evidence"], k
    packet = render(packets[variant])
    assert 0 < len(packet.encode()) <= 8192
    frozen.append(
        dict(
            question_id=k,
            question_type=kind,
            question=q["question"],
            answer=q["answer"],
            question_date=q["question_date"],
            Packet=packet,
        )
    )
    if "_abs" in k or not turns:
        continue
    labels = ["all", kind]
    if kind in ("multi-session", "temporal-reasoning"):
        labels.append("target")
        if not baseline[k]["correct"]:
            labels.append("miss")

    def complete(ms):
        return all(
            any(m["ID"] == i and m["Text"].strip() == t["content"].strip() for m in ms)
            for i, t in turns.items()
        )

    old = complete(packets["control"])
    for v, ms in packets.items():
        full = complete(ms)
        for label in labels:
            s = stats[label, v]
            s.update(
                n=1,
                full=int(full),
                gain=int(full and not old),
                loss=int(old and not full),
                ids=int(turns.keys() <= {m["ID"] for m in ms}),
                correct=int(baseline[k]["correct"] and full),
            )
for key, s in sorted(stats.items()):
    print(*key, *[s[c] for c in ("n", "full", "gain", "loss", "ids", "correct")])

(root / f"assoc/{variant}-input.json").write_text(json.dumps(frozen))
