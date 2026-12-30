"""Paired evaluation of structured abstention and a single retry."""

import json
from collections import Counter, defaultdict
from pathlib import Path
import re
import sys
import tiktoken

root = Path(".locomo/retry")
enc = tiktoken.get_encoding("o200k_base")


def load(p):
    return json.loads(p.read_bytes())


def compare(dataset, n, count, baseline):
    stats = defaultdict(Counter)
    costs = Counter()
    calls = 0
    ids = set()
    for i in range(1, n + 1):
        name = f"{dataset}-{i}"
        path = root / (name + ".scores")
        inputs = load(root / (name + ".json"))
        scores = load(path)
        for f, r in zip(inputs, scores, strict=True):
            assert f["id"] == r["ID"] and r["ID"] not in ids
            ids.add(r["ID"])
            assert r["Answer"].strip() and bool(r["Second"]) == r["Abstain"]
            assert r["Abstain"] or r["FirstCorrect"] == r["FinalCorrect"]
            assert (
                0 < len(f["packet"].encode()) <= 8192
                and 0 < len(f["alternate"].encode()) <= 8192
            )
            a, b, c = map(int, [f["baseline"], r["FirstCorrect"], r["FinalCorrect"]])
            labels = ["all", f["kind"]]
            if dataset == "locomo" and f["kind"] != "5":
                labels.append("standard")
            if "_abs" in f["id"]:
                labels.append("unanswerable")
            if r["Abstain"]:
                labels.append("retried")
            changed = f["packet"] != f["alternate"]
            primary = len(enc.encode_ordinary(f["packet"]))
            extra = len(enc.encode_ordinary(f["alternate"])) if r["Abstain"] else 0
            for label in labels:
                s = stats[label]
                s.update(
                    n=1,
                    base=a,
                    first=b,
                    final=c,
                    retry=int(r["Abstain"]),
                    shifted=int(changed and r["Abstain"]),
                    shiftOnly=c if changed else b,
                    wins=int(c > a),
                    loss=int(c < a),
                    rw=int(c > b),
                    rl=int(c < b),
                    missUnflagged=int(not c and not r["Abstain"]),
                    tokens=primary,
                    extra=extra,
                )
        for log in root.glob(name + "_*.log"):
            text = log.read_text()
            costs[i] += float(re.search(r"Accounted \$([\d.]+)", text)[1])
            calls += int(re.search(r"luna calls=(\d+)", text)[1])
    assert len(costs) == n and max(costs.values()) < 0.10
    assert stats["all"]["n"] == count and stats["all"]["base"] == baseline
    print(dataset, calls, sum(costs.values()), max(costs.values()))
    cols = "n base first final retry shifted shiftOnly wins loss rw rl missUnflagged".split()
    print(*cols)
    for k, s in stats.items():
        print(k, *[s[c] for c in cols])
    print(
        "mean evidence",
        stats["all"]["tokens"] / count,
        "retry overhead",
        stats["all"]["extra"] / count,
    )
    (root / f"{dataset}-summary.json").write_text(
        json.dumps(dict(stats=stats, costs=costs, calls=calls), indent=2)
    )


if __name__ == "__main__":
    for ds, n, total, base in [
        ("longmemeval", 20, 500, 431),
        ("locomo", 40, 1986, 1610),
    ]:
        if len(sys.argv) == 1 or ds in sys.argv:
            compare(ds, n, total, base)
