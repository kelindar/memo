"""Fit balanced prototypes from both synthetic pools, without using evaluation labels."""

import csv
import hashlib
import json
import unicodedata
from pathlib import Path

import numpy as np

root = Path(".locomo/assoc")


def key(s):
    return "".join(
        c for c in unicodedata.normalize("NFKC", s).casefold() if c.isalnum()
    )


def unit(a):
    a = np.asarray(a, dtype=np.float32)
    return a / np.linalg.norm(a, axis=-1, keepdims=True)


histories = {
    p.stem[7:]: json.loads(p.read_bytes()) for p in root.glob("export-conv-*.json")
}
held = {key(r["Text"]) for h in histories.values() for r in h}
rows = []
for pool in ("vetted", "diverse"):
    items = json.loads((root / f"{pool}.json").read_bytes())
    vectors = json.loads((root / f"{pool}-vectors.json").read_bytes())
    accepted = [
        r
        for r in items
        if (r["Probability"] >= 0.95 if r["Filler"] else r["Probability"] <= 0.05)
    ]
    for r, v in zip(accepted, vectors, strict=True):
        rows.append(dict(r, Source=pool, Vector=v, Key=key(r["Text"])))
rows.sort(key=lambda r: hashlib.sha256(r["Text"].encode()).digest())
vec = unit([r["Vector"] for r in rows])
similar = vec @ vec.T
seen = set()
kept = []
for i, r in enumerate(rows):
    k = r["Key"]
    if not k or k in seen or k in held or np.any(similar[i, kept] >= 0.97):
        continue
    seen.add(k)
    kept.append(i)
langs = sorted({r["Language"] for r in rows})
groups = {
    (lang, f): [
        i for i in kept if rows[i]["Language"] == lang and rows[i]["Filler"] == f
    ]
    for lang in langs
    for f in (False, True)
}
n = min(100, min(map(len, groups.values())))
print("accepted, unique, per group", len(rows), len(kept), n)
assert len(langs) == len(histories) == 10 and n >= 50 and vec.shape[1] == 512
chosen = []
for (lang, f), ids in groups.items():
    # Include the new counterexamples, then prefer semantically distinct examples.
    selected = []
    for source, limit in [("diverse", n // 2), (None, n)]:
        pool = [
            i
            for i in ids
            if i not in selected and (source is None or rows[i]["Source"] == source)
        ]
        while pool and len(selected) < limit:
            idx = (
                np.argmin(similar[np.ix_(pool, selected)].max(axis=1))
                if selected
                else 0
            )
            selected.append(pool.pop(idx))
    chosen.extend(selected)
    print(
        lang,
        "filler" if f else "keep",
        len(ids),
        "short",
        sum(len(rows[i]["Key"]) <= 8 for i in selected),
        "new",
        sum(rows[i]["Source"] == "diverse" for i in selected),
    )
with (root / "training-v2.csv").open("w", encoding="utf8", newline="") as file:
    w = csv.writer(file)
    w.writerow(["Language", "Class", "Text", "Filler probability", "Source"])
    for i in chosen:
        r = rows[i]
        w.writerow(
            [
                r["Language"],
                "filler" if r["Filler"] else "keep",
                r["Text"],
                r["Probability"],
                r["Source"],
            ]
        )
pair = unit(
    [
        vec[[i for i in chosen if rows[i]["Filler"] == f]].mean(axis=0)
        for f in (False, True)
    ]
)
assert np.isfinite(pair).all()
(root / "diverse.centers").write_text(
    json.dumps(dict.fromkeys(histories, pair.tolist()))
)
(root / "keep-filler-v2.f32").write_bytes(pair.astype("<f4").tobytes())
(root / "diverse-512.json").write_text(
    json.dumps(
        dict(
            model="qwen/qwen3-embedding-8b",
            dimensions=512,
            margin=0.05,
            keep=pair[0].tolist(),
            filler=pair[1].tolist(),
        ),
        indent=2,
    )
)
