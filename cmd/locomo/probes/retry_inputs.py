"""Freeze aligned 8 KiB packets for the structured retry trials."""

import json
from pathlib import Path

root = Path(".locomo")
out = root / "retry"
out.mkdir(exist_ok=True)


def read(path):
    return json.loads(path.read_bytes())


def save(dataset, rows, n, total):
    assert len(rows) == total and len({x["id"] for x in rows}) == total
    for i in range(0, total, n):
        (out / f"{dataset}-{i//n+1}.json").write_text(json.dumps(rows[i : i + n]))
    print(
        dataset,
        total,
        sum(r["baseline"] for r in rows),
        sum(r["packet"] != r["alternate"] for r in rows),
    )


rows = []
for f, g, r in zip(
    read(root / "assoc/length-input.json"),
    read(root / "assoc/shift-input.json"),
    map(json.loads, (root / "assoc/adopted-00.jsonl").read_bytes().splitlines()),
    strict=True,
):
    assert (
        f["question_id"] == g["question_id"] == r["question_id"]
        and f["Packet"] == r["evidence"]
    )
    rows.append(
        dict(
            id=f["question_id"],
            q=dict(question=f["question"], answer=f["answer"]),
            date=f["question_date"],
            kind=f["question_type"],
            packet=f["Packet"],
            alternate=g["Packet"],
            baseline=r["correct"],
        )
    )
save("longmemeval", rows, 25, 500)
rows = []
for s in read(Path("locomo10.json")):
    sid = s["sample_id"]
    path = root / f"qa/trial-probe-neutral-batch0-{sid}.trace"
    for h in s["conversation"].values():
        if isinstance(h, list):
            assert all(len(m["text"].encode()) <= 512 for m in h)
    for i, (q, r, v) in enumerate(
        zip(s["qa"], read(path), read(path.with_suffix(".scores")), strict=True)
    ):
        assert (
            i == r["Index"] == v["Index"]
            and v["ID"] == sid
            and v["Category"] == q["category"]
        )
        rows.append(
            dict(
                id=f"{sid}/{i}",
                q=q,
                kind=str(q["category"]),
                packet=r["Evidence"],
                alternate=r["Evidence"],
                baseline=v["Correct"][0],
            )
        )
save("locomo", rows, 50, 1986)
