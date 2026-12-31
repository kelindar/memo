"""Cache-first benchmark runner. Run from the repository root with Python 3.11+."""

import argparse
import hashlib
import json
import re
import subprocess
import sys
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
from decimal import Decimal
from pathlib import Path
from statistics import median

import precision
import support

ROOT = precision.ROOT
QA = Path(".locomo/retry")
EXE = ROOT / ("runner.exe" if sys.platform == "win32" else "runner")
SIZES = {"longmemeval": (500, 25), "locomo": (1986, 50)}
TRIALS = (
    "live",
    "selective",
    "preserve",
    "volume",
    "anchor",
    "ground",
    "match",
    "cascade",
    "route",
    "adaptive",
    "reason",
    "count",
    "panel",
    "check",
    "fusion",
    "complement",
    "completeness",
    "aggregate",
    "combined",
)
MODES = ("recall", "lookup", "top1", "aliases", "fuzzy")


def read(p):
    return json.loads(p.read_bytes())


def save(path, data):
    tmp = path.with_suffix(".tmp")
    tmp.write_text(json.dumps(data, ensure_ascii=False, indent=2), encoding="utf8")
    tmp.replace(path)


def charge(text):
    match = re.search(r"Accounted \$([0-9.]+)", text)
    if not match:
        raise ValueError("unknown cost, check batch log before resuming")
    return Decimal(match[1])


def invoke(key, budget, args):
    logs = ROOT / "logs"
    logs.mkdir(exist_ok=True)
    previous = list(logs.glob(key + ".*.log")) if budget else []
    spent = (
        sum((charge(p.read_text(encoding="utf8")) for p in previous), Decimal(0))
        if budget
        else Decimal(0)
    )
    left = max(Decimal(0), budget - spent)
    cmd = [str(EXE), "-kib", "8", "-budget", str(left), *args]
    # A truncated paid log blocks further paid calls until its cost is reconciled.
    log = logs / (f"{key}.{len(previous)}.log" if left else f"{key}.offline.txt")
    with log.open("xb" if left else "wb") as out:
        run = subprocess.run(cmd, stdout=out, stderr=subprocess.STDOUT)
    text = log.read_text(encoding="utf8", errors="replace")
    if run.returncode:
        raise RuntimeError(f"{key} failed. See {log}\n{text[-420:]}")
    cost = charge(text)
    if cost > left:
        raise ValueError("budget exceeded")
    return {
        "usd": float(cost),
        "luna": int(re.search(r"luna calls=(\d+)", text)[1]),
        "embedding_batches": int(re.search(r"embedding-8b batches=(\d+)", text)[1]),
    }


def report(ds, trial, rows, costs):
    expected = (
        114 if ds == "supportbench" else 89 if ds == "precision" else SIZES[ds][0]
    )
    if len(rows) != expected or len({r["id"] for r in rows}) != expected:
        raise ValueError("incomplete or duplicate result set")
    groups = {}
    for r in rows:
        keys = ["all", r["category"]]
        if ds == "locomo" and r["category"] != "5":
            keys.append("standard")
        if ds == "precision" and r["category"] != "Session":
            keys.append("single")
        for k in keys:
            c = groups.setdefault(k, Counter())
            c.update(
                n=1,
                correct=int(r["correct"]),
                gain=int(r["correct"] and not r["baseline"]),
                loss=int(r["baseline"] and not r["correct"]),
            )
    summary = dict(
        dataset=ds,
        trial=trial,
        groups=groups,
        usd=sum(i["usd"] for i in costs),
        peak=max(i["usd"] for i in costs),
        luna=sum(i["luna"] for i in costs),
        embedding_batches=sum(i["embedding_batches"] for i in costs),
    )
    if ds == "supportbench":
        summary.update(
            revision=support.DATA,
            evaluator=support.AMB,
            traps=sum(x["trap"] for x in rows),
            peak_bytes=max(x["bytes"] for x in rows),
        )
    if ds == "precision":
        if trial == "plain":
            metrics = precision.retrieval_metrics(rows)
            summary["retrieval"] = metrics
            print("Plain retrieval", metrics)
        summary["revision"] = precision.REV
        samples = [r["recall_us"] for r in rows if r["recall_us"]]
        summary["median_recall_us"] = median(samples) if samples else None
    save(ROOT / f"{ds}-{trial}.json", dict(summary=summary, batches=costs, rows=rows))
    print(ds, trial, end=" ")
    for key in ("all", "standard", "single", "Session"):
        if key in groups:
            c = groups[key]
            print(
                f"{key} {c['correct']}/{c['n']} {100*c['correct']/c['n']:.2f}% (+{c['gain']}/-{c['loss']})",
                end=" ",
            )
    print(
        f"USD {summary['usd']:.8f} Luna {summary['luna']} embeddings {summary['embedding_batches']}",
        flush=True,
    )

    if ds == "supportbench":
        print("Traps", summary["traps"], "Peak evidence bytes", summary["peak_bytes"])
        for k, c in groups.items():
            if k != "all":
                print(k, c["correct"], "/", c["n"])
    return summary


def run_support(args):
    questions = support.prepare(args.fetch)
    costs, results = [], []
    for batch in range(1, 4) if args.budget else [0]:
        flags = ["-dataset", "supportbench", "-trial-batch", str(batch)]
        costs.append(invoke(f"supportbench-{batch}", args.budget, flags))
        results.extend(read(ROOT / "support-results.json"))
    return report("supportbench", "live", support.score(questions, results), costs)


def run_precision(args):
    repo = precision.SOURCE
    if not repo.exists():
        if not args.fetch:
            raise ValueError(
                "PrecisionMemBench missing. Use --fetch to download the pinned fixtures."
            )
        subprocess.run(
            [
                "git",
                "clone",
                "--no-checkout",
                "https://github.com/tenurehq/precisionMemBench.git",
                str(repo),
            ],
            check=True,
        )
        subprocess.run(
            ["git", "-C", str(repo), "checkout", "--detach", precision.REV], check=True
        )
    if (
        subprocess.check_output(
            ["git", "-C", str(repo), "rev-parse", "HEAD"], text=True
        ).strip()
        != precision.REV
    ):
        raise ValueError("unexpected PrecisionMemBench revision")
    subprocess.run(
        ["git", "-C", str(repo), "diff", "--quiet", "HEAD", "--", "fixtures", "src"],
        check=True,
    )

    def evaluate(plain):
        precision.prepare(plain=plain)
        name = "precision-plain" if plain else "precision"
        flags = ["-dataset", name]
        modes = ("plain", "plain-top1") if plain else MODES
        if plain and args.select:
            flags.append("-read")
            modes += ("selected",)
        cost = invoke(name, args.budget, flags)
        base = precision.score(modes[0])
        reports = {}
        for mode in modes:
            rows = precision.score(mode)
            for row, ref in zip(rows, base, strict=True):
                row["baseline"] = ref["correct"]
            primary = "lookup" if not plain else "selected" if args.select else "plain"
            reports[mode] = report(
                "precision",
                mode,
                rows,
                [cost if mode == primary else dict(usd=0, luna=0, embedding_batches=0)],
            )
        return reports

    outputs = {}
    if args.dataset != "precision-plain":
        outputs["precision"] = evaluate(False)["lookup"]
    if args.dataset != "precision":
        plain = evaluate(True)
        outputs["precision-plain"] = plain["plain"]
        if args.select:
            outputs["precision-selected"] = plain["selected"]
    return outputs


def run_qa(ds, trial, args):
    total, size = SIZES[ds]
    variant = "structured-retry" if trial == "selective" else "retry-" + trial
    rows = []
    costs = []
    staged = ROOT / "batches"
    staged.mkdir(exist_ok=True)

    def batch(i):
        start = (i - 1) * size
        rows = []
        prefix = QA / f"{ds}-{i}"
        if not prefix.with_suffix(".json").exists():
            raise ValueError(
                "Frozen QA inputs missing. Use --trial live for the current library. See bench/README.md."
            )
        fixtures = read(prefix.with_suffix(".json"))
        if len(fixtures) != min(size, total - start):
            raise ValueError(f"incomplete {prefix}")
        if trial in ("route", "adaptive"):
            suffix = ".volume" if trial == "route" else ".adaptive"
            packets = read(prefix.with_suffix(suffix))
            for x in fixtures:
                x["packet"] = packets[x["id"]]
        for x in fixtures:
            if not 0 < len(x["packet"].encode()) <= 8192:
                raise ValueError("invalid packet")
        key = f"{ds}-{trial}-{i}"
        out = staged / (key + ".json")
        cost = invoke(
            key,
            args.budget,
            [
                "-dataset",
                ds,
                "-focus-trial",
                variant,
                "-read",
                "-openai",
                "-trial-batch",
                str(i),
                "-bench-output",
                str(out),
            ],
        )

        for x, y in zip(fixtures, read(out), strict=True):
            if (
                x["id"] != y["ID"]
                or len(y.get("RetryText", "").encode()) > 8192
                or y.get("SelectorBytes", 0) > 8192
            ):
                raise ValueError("invalid result")
            second = y["Second"] if y.get("Evidence") != "rejected" else ""
            rows.append(
                dict(
                    id=x["id"],
                    category=x["kind"],
                    baseline=x["baseline"],
                    correct=y["FinalCorrect"],
                    answer=second or y["Answer"],
                    retried=bool(y["Second"]),
                    packet_sha256=hashlib.sha256(x["packet"].encode()).hexdigest(),
                )
            )
        return rows, cost

    with ThreadPoolExecutor(args.jobs) as workers:
        batches = (total + size - 1) // size
        for start in range(1, batches + 1, args.jobs):
            for items, cost in workers.map(
                batch, range(start, min(start + args.jobs, batches + 1))
            ):
                rows.extend(items)
                costs.append(cost)
    report(ds, trial, rows, costs)


def run_live(ds, args):
    # Batch zero rebuilds the entire index once. Paid batches are disjoint.
    rows = []
    costs = []
    total, size = SIZES[ds]
    batches = (
        range(1, total // size + 1)
        if args.budget and ds == "longmemeval"
        else range(1, 6) if args.budget else [0]
    )
    dataset = read(
        Path(".locomo/lme.json") if ds == "longmemeval" else Path("locomo10.json")
    )
    for i in batches:
        prefix = ROOT / f"{ds}-live-{i}"
        flags = [
            "-read",
            "-openai",
            "-trial-batch",
            str(i),
            "-bench-output",
            str(prefix),
            "-dataset",
            ds,
        ]
        if ds == "locomo":
            flags += ["-mode", "focused", "-n", "0", "-qwen", "-focus-trial", "library"]
        costs.append(invoke(prefix.name, args.budget, flags))
        if ds == "longmemeval":
            histories = dataset[(i - 1) * size : i * size] if i else dataset
            for h, line in zip(
                histories, prefix.read_bytes().splitlines(), strict=True
            ):
                x = json.loads(line)
                if x["question_id"] != h["question_id"]:
                    raise ValueError("history mismatch")
                rows.append(
                    dict(
                        id=x["question_id"],
                        category=h["question_type"],
                        correct=x["correct"],
                        answer=x["hypothesis"],
                        evidence=x["evidence"],
                    )
                )
        else:
            for history in dataset:
                sid = history["sample_id"]
                result = read(Path(f"{prefix}-{sid}.json"))
                for t, v in zip(result["Trace"], result["Scores"], strict=True):
                    j = t["Index"]
                    if (
                        v["Index"] != j
                        or v["ID"] != sid
                        or v["Category"] != history["qa"][j]["category"]
                    ):
                        raise ValueError("history mismatch")
                    rows.append(
                        dict(
                            id=f"{sid}/{j}",
                            category=str(v["Category"]),
                            correct=v["Correct"][0],
                            answer=t["Answer"],
                            evidence=t["Evidence"],
                        )
                    )
    controls = {}
    for p in QA.glob(ds + "-*.json"):
        if p.stem.split("-")[-1].isdigit():
            for x in read(p):
                controls[x["id"]] = x["baseline"]
    for r in rows:
        packet = r.pop("evidence").encode()
        if not 0 < len(packet) <= 8192:
            raise ValueError("invalid evidence size")
        r.update(
            baseline=controls[r["id"]] if controls else r["correct"],
            packet_sha256=hashlib.sha256(packet).hexdigest(),
        )
    return report(ds, "live", rows, costs)


def check_suite(reports):
    targets = [
        ("longmemeval", "live", "all", 500, 90),
        ("locomo", "live", "standard", 1540, 80),
        ("locomo", "live", "all", 1986, 81),
        ("precision-plain", "plain", "all", 89, 70),
        ("supportbench", "live", "all", 114, 80),
    ]
    checks = []
    for ds, trial, group, size, minimum in targets:
        report = reports[ds]
        scores = report["groups"][group]
        if (
            report["dataset"] != ds.removesuffix("-plain")
            or report["trial"] != trial
            or scores["n"] != size
        ):
            raise ValueError(f"wrong trial or incomplete coverage for {ds} {group}")
        hits = scores["correct"]
        passed = hits * 100 >= size * minimum
        if ds == "precision-plain":
            passed = passed and precision.passes(report["retrieval"])
        checks.append(
            dict(
                dataset=ds,
                trial=trial,
                group=group,
                n=size,
                correct=hits,
                minimum_pct=minimum,
                passed=passed,
            )
        )
        print(
            f"{'PASS' if passed else 'FAIL'} {ds} {trial} {group} {hits}/{size} (target {minimum}%)"
        )
    save(ROOT / "suite.json", dict(checks=checks, reports=reports))
    if not all(c["passed"] for c in checks):
        raise SystemExit("Benchmark target missed")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "dataset",
        nargs="?",
        default="smoke",
        choices=[
            "smoke",
            "all",
            "precision",
            "precision-plain",
            "supportbench",
            *SIZES,
        ],
    )
    parser.add_argument(
        "--trial",
        action="append",
        choices=TRIALS,
        help="repeat for paired QA comparisons",
    )
    parser.add_argument(
        "--budget",
        type=Decimal,
        default=Decimal(0),
        help="USD per batch including previous attempts. Default cache only",
    )
    parser.add_argument(
        "--fetch",
        action="store_true",
        help="download pinned benchmark data if missing",
    )
    parser.add_argument(
        "--jobs",
        type=int,
        choices=range(1, 5),
        default=1,
        help="concurrent frozen QA batches",
    )
    parser.add_argument(
        "--select",
        action="store_true",
        help="also run two Luna selectors after plain Recall on PrecisionMemBench",
    )
    args = parser.parse_args()
    if args.select and args.dataset not in ("precision-plain", "all"):
        parser.error("--select requires precision-plain or all")
    if (
        not args.budget.is_finite()
        or not 0 <= args.budget <= Decimal(".095")
        or args.budget.as_tuple().exponent < -9
    ):
        parser.error("budget must be 0 to 0.095 with at most nine decimal places")
    ROOT.mkdir(parents=True, exist_ok=True)
    if args.dataset in ("smoke", "all"):
        if args.dataset == "smoke" and (args.trial or args.fetch or args.select):
            parser.error("smoke runs the fixed local samples only")
        import smoke

        improved = smoke.main(args.budget)
        if args.dataset == "smoke":
            return
        if not improved and args.budget:
            print("No sample improvement. Full replay limited to cached results.")
            args.budget = Decimal(0)
    subprocess.run(["go", "build", "-o", str(EXE), "./cmd/locomo"], check=True)
    reports = {}
    if args.dataset in ("precision", "precision-plain", "all"):
        reports.update(run_precision(args))
    if args.dataset in ("supportbench", "all"):
        reports["supportbench"] = run_support(args)
    for ds in SIZES:
        if args.dataset in (ds, "all"):
            for trial in args.trial or ["live"]:
                if trial == "live":
                    reports[ds] = run_live(ds, args)
                else:
                    run_qa(ds, trial, args)
    if args.dataset == "all" and (not args.trial or "live" in args.trial):
        for mode in ["lookup", "plain"] + (["selected"] if args.select else []):
            subprocess.run(["node", "bench/verify_precision.mjs", mode], check=True)
        check_suite(reports)


if __name__ == "__main__":
    main()
