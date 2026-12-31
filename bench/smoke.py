"""Fixed, cache-first regression samples. Never populate embeddings or run a full judge."""

import os
import subprocess
from collections import defaultdict
from decimal import Decimal
from pathlib import Path
from statistics import mean
from types import SimpleNamespace

import beam
import beam_score
import check_dev
import dev
import fixtures
import packets
import precision
import run
import sources

ROOT = run.ROOT / "smoke"
BASELINE = Path(__file__).with_name("smoke_baseline.json")


def strata(pairs, size):
    groups = defaultdict(list)
    for group, uid in pairs:
        groups[group].append(uid)
    return sorted(
        uid
        for group, rows in groups.items()
        for uid in sorted(rows, key=dev.key)[: size(group)]
    )


def samples():
    ids = dev.split(ROOT)
    raw = run.read(run.ROOT.parent / "support/supportbench/supportbench.json")
    ids["supportbench"] = strata(
        ((q["category"], q["id"]) for q in raw["questions"]), lambda _: 8
    )
    ids["precision"] = strata(
        ((case["category"], case["caseId"]) for case, _ in precision.cases()),
        lambda group: 12 if group == "Session" else 2,
    )
    for ds in ("beam1M", "beam10M"):
        ids[ds] = [k for k in ids["beam"] if k.startswith(ds[4:] + "/")]
    del ids["beam"]
    return ids


def retrieve(ids):
    import evidence

    ROOT.mkdir(exist_ok=True)
    fixtures.prepare(ROOT)
    beam.prepare(ROOT)
    sources.prepare(True)
    evidence.prepare(False, ROOT, set(ids["supportbench"]))
    for fixture in ("beam10M", "beam1M", "dev", "mixed"):
        print("Retrieving", fixture, flush=True)
        env = dict(
            os.environ, MEMO_SMOKE="1", MEMO_FIXTURE=fixture, MEMO_CANDIDATES="0"
        )
        subprocess.run(
            [
                "go",
                "test",
                "-tags",
                "bench",
                "-run",
                "^TestDevRetrieval$",
                "-parallel",
                "8" if fixture == "dev" else "3",
                "-count=1",
                "-timeout",
                "45m",
                ".",
            ],
            env=env,
            check=True,
        )


def compare(before, after):
    if not before or before.keys() != after.keys():
        raise ValueError("sample IDs changed")
    return dict(
        n=len(before),
        baseline=mean(before.values()),
        score=mean(after.values()),
        gains=[k for k in before if after[k] > before[k]],
        losses=[k for k in before if after[k] < before[k]],
    )


def gate(report):
    if any(r["score"] < r["baseline"] for r in report.values()):
        raise SystemExit("Sample regression detected")
    return any(r["score"] > r["baseline"] for r in report.values())


def main(budget):
    import documents
    import evidence

    ids = samples()
    baseline = run.read(BASELINE)
    if ids.keys() != baseline.keys() or any(
        sorted(baseline[k]) != sorted(v) for k, v in ids.items()
    ):
        raise ValueError("sample differs from pinned baseline")
    retrieve(ids)
    subprocess.run(["go", "build", "-o", str(run.EXE), "./cmd/locomo"], check=True)
    run.run_precision(
        SimpleNamespace(
            dataset="precision-plain", select=False, fetch=False, budget=Decimal(0)
        )
    )
    rows = run.read(run.ROOT / "precision-plain.json")["rows"]
    actual = {
        "precision": {
            x["id"]: x["correct"] for x in rows if x["id"] in ids["precision"]
        }
    }
    costs = []
    for ds in ("locomo", "longmemeval", "beam1M", "beam10M"):
        fixture = (ds if ds.startswith("beam") else "dev") + "-evidence"
        jobs = packets.jobs(ds, ROOT, fixture)
        path = f"{ds}-single-dev.json"
        packets.evaluate(ds, ROOT, jobs, budget, path, fixture)
        result = check_dev.measurement(ROOT, path, fixture)
        costs.extend(result["costs"])
        if ds.startswith("beam"):
            beam_score.grade(ds, budget, ROOT)
            result = check_dev.measurement(ROOT, f"{ds}-score-dev.json", fixture)
            costs.extend(result["costs"])
            actual[ds] = result["scores"]
        else:
            actual[ds] = check_dev.checked_rows(result, ids[ds])

    data = run.read(run.ROOT / "support.json")
    data["Questions"] = [q for q in data["Questions"] if q["ID"] in ids["supportbench"]]
    traces = run.read(ROOT / "mixed-evidence-traces.json")
    documents.score(
        data,
        {k: t["Packet"] for k, t in traces.items()},
        evidence.RESOLVE,
        budget,
        "smoke/support.json",
        "smoke/mixed-evidence",
    )
    result = check_dev.measurement(ROOT, "support.json", "mixed-evidence")
    costs.extend(result["costs"])
    actual["supportbench"] = check_dev.checked_rows(result, ids["supportbench"])
    report = {ds: compare(baseline[ds], actual[ds]) for ds in ids}
    standard = {k for k, q in packets.references("locomo", ROOT) if q["Category"] != 5}
    report["standard"] = compare(
        *(
            {k: v for k, v in scores["locomo"].items() if k in standard}
            for scores in (baseline, actual)
        )
    )
    for ds, r in report.items():
        print(
            f"{ds} n={r['n']} {r['baseline']:.2%} -> {r['score']:.2%} +{len(r['gains'])}/-{len(r['losses'])}"
        )
    print(
        "Smoke USD",
        sum(c["usd"] for c in costs),
        "embedding batches",
        sum(c["embedding_batches"] for c in costs),
    )
    run.save(ROOT / "report.json", dict(results=report, costs=costs))
    return gate(report)
