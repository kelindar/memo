"""Score only IDs retained in the retrieved evidence. Keep labels out of ranking."""

import json
from statistics import mean
from pathlib import Path
from collections import defaultdict


def evaluate(labels, traces):
    if set(labels) != set(traces):
        raise ValueError("incomplete trace")
    rows = defaultdict(list)
    for uid, (ds, targets) in labels.items():
        trace = traces[uid]
        if not 0 < trace["Bytes"] <= 8192:
            raise ValueError("invalid packet size")
        if not targets:
            continue
        ids = trace["Packed"]
        if ds == "longmemeval":
            ids = [item.split("-", 1)[0] for item in ids]
        gold = set(targets)
        fraction = len(gold.intersection(ids)) / len(gold)
        rows[ds].append(fraction)
        if ds == "longmemeval" and not uid.endswith("_abs"):
            rows["longmemeval-answerable"].append(fraction)
    return {
        ds: dict(
            count=len(v), recall=mean(v), all_found=v.count(1), none_found=v.count(0)
        )
        for ds, v in rows.items()
    }


if __name__ == "__main__":
    root = Path(".locomo/bench")
    print(
        json.dumps(
            evaluate(
                json.loads((root / "dev-labels.json").read_bytes()),
                json.loads((root / "dev-traces.json").read_bytes()),
            ),
            indent=2,
        )
    )
