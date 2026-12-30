"""Validate full paired LongMemEval runs against the adopted production replay."""

from pathlib import Path
import json
import re
import statistics
from collections import Counter, defaultdict
import tiktoken

d = Path(".locomo/assoc")
enc = tiktoken.get_encoding("o200k_base")


def lines(p):
    return list(map(json.loads, p.read_bytes().splitlines()))


base = lines(d / "adopted-00.jsonl")
assert len(base) == 500 and sum(r["correct"] for r in base) == 431
for v in ["shift", "inference", "joint"]:
    frozen = json.loads((d / f"{v}-input.json").read_bytes())
    rows = [r for i in range(1, 21) for r in lines(d / f"scored-{v}-{i:02d}.jsonl")]
    stats = defaultdict(Counter)
    for a, b, f in zip(base, rows, frozen, strict=True):
        assert a["question_id"] == b["question_id"] == f["question_id"]
        assert (
            0 < len(b["evidence"].encode()) <= 8192
            and b["evidence"] == f["Packet"]
            and b["hypothesis"].strip()
        )
        labels = ["all", f["question_type"]]
        if "_abs" in a["question_id"]:
            labels.append("abs")
        if a["hypothesis"].lower().startswith("not enough information"):
            labels.append("abstained")
        for label in labels:
            stats[label].update(
                n=1,
                correct=int(b["correct"]),
                wins=int(b["correct"] and not a["correct"]),
                loss=int(a["correct"] and not b["correct"]),
            )
    costs = Counter()
    calls = 0
    for p in d.glob(v + "-*.log"):
        t = p.read_text()
        costs[p.stem.split("_")[0]] += float(re.search(r"Accounted \$([\d.]+)", t)[1])
        calls += int(re.search(r"luna calls=(\d+)", t)[1])
    assert len(costs) == 20 and max(costs.values()) < 0.1
    print(
        v,
        calls,
        sum(costs.values()),
        max(costs.values()),
        round(
            statistics.mean(len(enc.encode_ordinary(r["evidence"])) for r in rows), 1
        ),
    )
    for k, x in stats.items():
        print(k, *[x[col] for col in ["n", "correct", "wins", "loss"]])
    print(
        "Abstention-only replay",
        431 + stats["abstained"]["wins"] - stats["abstained"]["loss"],
    )
