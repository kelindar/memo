"""Score packets produced by Bank.Evidence, with the existing single-read judges."""

import argparse
import json
from decimal import Decimal

import documents
import packets
import run
import check_dev
from token_trials import RESOLVE


def prepare(expand, folder=run.ROOT, selected=None):
    root = run.ROOT
    raw = run.read(root.parent / "support/supportbench/supportbench.json")
    users = {q["ID"]: q["User"] for q in run.read(root / "support.json")["Questions"]}
    path = root / ("expanded.jsonl" if expand else "unified.jsonl")
    with path.open(encoding="utf8") as f, (folder / "mixed.jsonl").open(
        "w", encoding="utf8"
    ) as out:
        for line in f:
            bank = json.loads(line)
            queries = bank["queries"]
            bank["queries"] = {
                k: q
                for k, q in queries.items()
                if k in users and (selected is None or k in selected)
            }
            if not bank["queries"]:
                continue
            bank.pop("windows", None)
            (owner,) = {users[k] for k in bank["queries"]}
            prefix = (
                f"Request from {raw['users'][owner]['name']} at {raw['asked_at']}\n"
            )
            bank["prefix"] = dict.fromkeys(bank["queries"], prefix)
            if expand:
                bank["rewrites"] = {
                    k: [queries["0/" + k], queries["1/" + k]] for k in bank["queries"]
                }
            print(json.dumps(bank, ensure_ascii=False), file=out)


def check():
    root = run.ROOT
    folder = root / "full"
    ids = run.read(folder / "ids.json")
    passed = True
    for ds in ("longmemeval", "locomo"):
        old = check_dev.measurement(folder, f"{ds}-single-full.json", "dev")
        new = check_dev.measurement(folder, f"{ds}-evidence.json", "dev-evidence")
        before = check_dev.checked_rows(old, ids[ds])
        after = check_dev.checked_rows(new, ids[ds])
        groups = {ds: list(before)}
        if ds == "locomo":
            groups["standard"] = [
                k for k, q in packets.references(ds, folder) if q["Category"] != 5
            ]
        else:
            groups["abstentions"] = [k for k in before if k.endswith("_abs")]
        for name, keys in groups.items():
            gains = sum(after[k] and not before[k] for k in keys)
            losses = sum(before[k] and not after[k] for k in keys)
            print(
                name, sum(after[k] for k in keys), "/", len(keys), f"+{gains} -{losses}"
            )
            passed &= gains >= losses
    support = check_dev.measurement(
        root, "supportbench-evidence.json", "mixed-evidence"
    )
    correct = sum(check_dev.checked_rows(support, ids["supportbench"]).values())
    print("SupportBench", correct, "/ 114")
    plain = run.read(root / "precision-plain.json")
    scores = plain["summary"]
    print("Plain Recall", scores["groups"]["all"]["correct"], "/ 89")
    if (
        not passed
        or correct < 97
        or scores["trial"] != "plain"
        or scores["groups"]["all"]["n"] != 89
        or scores["groups"]["all"]["correct"] < 68
        or not run.precision.passes(run.precision.retrieval_metrics(plain["rows"]))
    ):
        raise SystemExit("Evidence check failed")


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument(
        "action", choices=("prepare", "supportbench", "longmemeval", "locomo", "check")
    )
    p.add_argument("--expand", action="store_true")
    p.add_argument("--budget", type=Decimal, default=Decimal(0))
    args = p.parse_args()
    if (
        not args.budget.is_finite()
        or not 0 <= args.budget <= Decimal(".095")
        or args.budget.as_tuple().exponent < -9
    ):
        p.error("invalid budget")
    if args.action == "check":
        check()
    elif args.action == "prepare":
        prepare(args.expand)
    elif args.action == "supportbench":
        traces = run.read(run.ROOT / "mixed-evidence-traces.json")
        documents.score(
            run.read(run.ROOT / "support.json"),
            {k: t["Packet"] for k, t in traces.items()},
            RESOLVE,
            args.budget,
            "supportbench-evidence.json",
            "mixed-evidence",
        )
    else:
        folder = run.ROOT / "full"
        jobs = packets.jobs(args.action, folder, "dev-evidence")
        packets.evaluate(
            args.action,
            folder,
            jobs,
            args.budget,
            args.action + "-evidence.json",
            "dev-evidence",
            workers=4,
        )
