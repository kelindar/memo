"""Fit two normalized 512d centroids. Exclude held-out texts from training."""

from pathlib import Path
import hashlib
import json
import sys
import struct

import numpy as np

root = Path(".locomo/assoc")


def load(name):
    return json.loads((root / name).read_bytes())


def normalize(v):
    a = np.asarray(v, dtype=np.float32)
    norm = np.linalg.norm(a, axis=-1, keepdims=True)
    assert (norm > 0).all()
    return a / norm


def digest(row):
    return hashlib.sha256(row["Text"].encode()).digest()


histories = {p.stem[7:]: load(p.name) for p in sorted(root.glob("export-conv-*.json"))}
assert len(histories) == 10
labels = load("labels-false.json")
synthetic = "synthetic" in sys.argv
if synthetic:
    rows = load("vetted.json")
    vecs = load("vetted-vectors.json")
    good = [
        r
        for r in rows
        if (r["Filler"] and r["Probability"] >= 0.95)
        or (not r["Filler"] and r["Probability"] <= 0.05)
    ]
    for r, v in zip(good, vecs, strict=True):
        r["Vector"] = v
    print("Accepted", len(good), "filler", sum(r["Filler"] for r in good))
    for lang in sorted({r["Language"] for r in rows}):
        group = [r for r in good if r["Language"] == lang]
        print(
            lang, sum(r["Filler"] for r in group), sum(not r["Filler"] for r in group)
        )
    remove = {r["Text"].casefold() for h in histories.values() for r in h}
    unique = {
        r["Text"].casefold(): r for r in good if r["Text"].casefold() not in remove
    }
    print("Unique nonoverlapping", len(unique))
for n in [1000] if synthetic else [16, 128, 1000]:
    name = "synthetic" if synthetic else "centroid" + str(n)
    centers = {}
    selected = tp = positive = 0
    for sid, h in histories.items():
        if synthetic:
            items = list(unique.values())
        else:
            held = {r["Text"].casefold() for r in h}
            items = list(
                {
                    r["Text"].casefold(): r
                    for s, hh in histories.items()
                    if sid != s
                    for r in hh
                    if r["Text"].casefold() not in held
                }.values()
            )
            for r in items:
                r["Filler"] = labels[r["Text"]] == 8
        groups = [
            sorted([r for r in items if r["Filler"] == k], key=digest)[:n]
            for k in (False, True)
        ]
        means = normalize(
            [normalize([r["Vector"] for r in group]).mean(axis=0) for group in groups]
        )
        centers[sid] = means.tolist()
        scores = normalize([r["Vector"] for r in h]) @ means.T
        drop = (scores[:, 1] - scores[:, 0]) >= 0.05
        ref = np.array([labels[r["Text"]] == 8 for r in h])
        selected += int(drop.sum())
        tp += int((drop & ref).sum())
        positive += int(ref.sum())
    print(name, selected, tp, positive, round(tp / max(selected, 1), 4))
    (root / (name + ".centers")).write_text(json.dumps(centers))

if synthetic:
    # For fixed inference only the two normalized vectors need to ship.
    pair = next(iter(centers.values()))
    assert all(x == pair for x in centers.values())
    (root / "synthetic-512.json").write_text(
        json.dumps(
            {
                "model": "qwen/qwen3-embedding-8b",
                "dimensions": 512,
                "margin": 0.05,
                "keep": pair[0],
                "filler": pair[1],
            },
            indent=2,
        )
    )
    (root / "keep-filler.f32").write_bytes(struct.pack("<1024f", *pair[0], *pair[1]))
    print("Training counts", len(groups[0]), len(groups[1]))
