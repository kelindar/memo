"""Answer fixed packets once with the shared reader and the original QA judges."""

import argparse
from concurrent.futures import ThreadPoolExecutor
from decimal import Decimal
import hashlib
import json
from pathlib import Path
import run
from dev import ROOT, split, artifacts


def trace_hash(folder, fixture):
    with (folder / f"{fixture}-traces.json").open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def generate(prompts, label, budget, size=30, judge=None):
    costs = []
    output = {}
    items = [dict(ID=k, JudgePrompt=p) for k, p in prompts.items()]
    if judge:
        for item in items:
            item["JudgeModel"] = judge
    for i in range(0, len(items), size):
        batch = items[i : i + size]
        name = label + "-" + hashlib.sha256(json.dumps(batch).encode()).hexdigest()[:20]
        path = run.ROOT / (name + ".json")
        run.save(path, batch)
        costs.append(
            run.invoke(
                name, budget, ["-dataset", "packets", "-bench-output", str(path)]
            )
        )
        for job, out in zip(
            batch, run.read(path.with_suffix(".json.out")), strict=True
        ):
            if out["ID"] != job["ID"]:
                raise ValueError("mismatched result")
            output[out["ID"]] = json.loads(out["Answer"])
    return output, costs


def references(ds, folder):
    if ds == "longmemeval":
        for h in json.loads((ROOT / "lme.json").read_bytes()):
            yield h["question_id"], dict(
                Question=h["question"],
                Reference=h["answer"],
                Kind=h["question_type"],
                Date=h["question_date"][:10].replace("/", "-"),
                Grade=ds,
            )
    elif ds == "locomo":
        for h in json.loads(Path("locomo10.json").read_bytes()):
            for i, q in enumerate(h["qa"]):
                yield f"{h['sample_id']}/{i}", dict(
                    Question=q["question"],
                    Reference=q.get("answer"),
                    Category=q["category"],
                    Grade=ds,
                )
    else:
        with (folder / f"{ds}.jsonl").open(encoding="utf8") as f:
            for line in f:
                for uid, q in json.loads(line)["queries"].items():
                    yield uid, dict(Question=q)


def jobs(ds, folder, fixture=None):
    ids = split(folder)
    scope = ds.removeprefix("beam") + "/"
    selected = (
        {uid for uid in ids["beam"] if uid.startswith(scope)}
        if ds.startswith("beam")
        else set(ids[ds])
    )
    fixture = fixture or (ds if ds.startswith("beam") else "dev")
    traces = run.read(folder / f"{fixture}-traces.json")
    rows = []
    for uid, meta in references(ds, folder):
        if uid in selected:
            packet = traces[uid]["Packet"]
            if not 0 < len(packet.encode()) == traces[uid]["Bytes"] <= 8192:
                raise ValueError(uid)
            if ds.startswith("beam") and packet.startswith("[1970-01-01]\n"):
                packet = packet.removeprefix("[1970-01-01]\n")
            rows.append(dict(ID=uid, Packet=packet, **meta))
    if len(rows) != len(selected) or {r["ID"] for r in rows} != selected:
        raise ValueError("incomplete dev split")
    return rows


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument(
        "dataset", choices=("locomo", "longmemeval", "beam1M", "beam10M")
    )
    parser.add_argument("--budget", type=Decimal, default=Decimal(0))
    parser.add_argument("--full", action="store_true")
    args = parser.parse_args()
    if (
        not args.budget.is_finite()
        or not 0 <= args.budget <= Decimal(".095")
        or args.budget.as_tuple().exponent < -9
    ):
        parser.error("invalid budget")
    ds = args.dataset
    folder = artifacts(args.full)
    src = jobs(ds, folder)
    evaluate(
        ds,
        folder,
        src,
        args.budget,
        f"{ds}-single-{'full' if args.full else 'dev'}.json",
    )


def evaluate(ds, folder, src, budget, output, fixture=None, workers=1):
    rows = []
    costs = []

    def score(i):
        batch = src[i : i + 40]
        key = (
            f"packet-{ds}-{i//40}-"
            + hashlib.sha256(json.dumps(batch, sort_keys=True).encode()).hexdigest()[
                :16
            ]
        )
        path = run.ROOT / (key + ".json")
        run.save(path, batch)
        cost = run.invoke(
            key, budget, ["-dataset", "packets", "-bench-output", str(path)]
        )
        return batch, run.read(Path(str(path) + ".out")), cost

    with ThreadPoolExecutor(workers) as pool:
        batches = list(pool.map(score, range(0, len(src), 40)))
    for batch, results, cost in batches:
        costs.append(cost)
        for x, y in zip(batch, results, strict=True):
            if (
                x["ID"] != y["ID"]
                or not y["Answer"]
                or ("Grade" in x and not isinstance(y["Correct"], bool))
            ):
                raise ValueError("bad answer")
            rows.append(y)
    run.save(
        folder / output,
        dict(
            rows=rows,
            costs=costs,
            trace=trace_hash(
                folder, fixture or (ds if ds.startswith("beam") else "dev")
            ),
        ),
    )
    print(
        ds,
        len(rows),
        "USD",
        sum(c["usd"] for c in costs),
        "Luna",
        sum(c["luna"] for c in costs),
    )
    if not ds.startswith("beam"):
        print("Correct", sum(r["Correct"] for r in rows), "/", len(rows))
        if ds == "longmemeval":
            abstain = [r["Correct"] for r in rows if r["ID"].endswith("_abs")]
            print("Abstention", sum(abstain), "/", len(abstain))


if __name__ == "__main__":
    main()
