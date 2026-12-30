"""Check association packets and score against the public no-keyword control."""

from collections import Counter
from statistics import mean, median
from pathlib import Path
import sys
import re
import csv
from languages_report import measure, read, report, header

root = Path(".locomo/assoc")
samples = read(Path("locomo10.json"))
methods = "neutral type density prototype semantic adjacency activation typed".split()
if (root / "combined-conv-26.json").exists():
    methods.append("combined")


if Path(".locomo/probes/probe-pruned-conv-26.json").exists():
    methods.append("pruned")


if Path(".locomo/probes/probe-retain-conv-26.json").exists() and (
    "coverage" in sys.argv
    or all(
        Path(f".locomo/qa/trial-probe-retain-batch0-{s['sample_id']}.scores").exists()
        for s in samples
    )
):
    methods.append("retain")


if Path(".locomo/probes/probe-protodensity-conv-26.json").exists() and (
    "coverage" in sys.argv
    or all(
        Path(
            f".locomo/qa/trial-probe-protodensity-batch0-{s['sample_id']}.scores"
        ).exists()
        for s in samples
    )
):
    methods.append("protodensity")


for variant in ("guarded", "aware", "synthetic"):
    if (root / f"{variant}-conv-26.json").exists() and (
        "coverage" in sys.argv
        or all(
            Path(
                f".locomo/qa/trial-probe-{variant}-batch0-{s['sample_id']}.scores"
            ).exists()
            for s in samples
        )
    ):
        methods.append(variant)


offline = ("redundancy", "centroid16", "centroid128", "centroid1000", "synthetic", "diverse")
if "coverage" in sys.argv:
    methods.extend(v for v in offline if v not in methods and (root / f"{v}-conv-26.json").exists())


def labels(sample):
    known = {
        turn["dia_id"]
        for turns in sample["conversation"].values()
        if isinstance(turns, list)
        for turn in turns
    }
    for q in sample["qa"]:
        found = set()
        if q["category"] != 5:
            for ref in q.get("evidence", []):
                ids = set(re.findall(r"D[0-9]+:[0-9]+", ref))
                if re.sub(r"D[0-9]+:[0-9]+", "", ref).strip(" ;,") or ids - known:
                    found.clear()
                    break
                found.update(ids)
        yield found


def transitions(method):
    changes = Counter()
    for s in samples:
        sid = s["sample_id"]
        control = read(root / f"neutral-{sid}.json")
        packets = (
            read(Path(f".locomo/probes/probe-{method}-{sid}.json"))
            if method in ("pruned", "retain")
            else read(root / f"{method}-{sid}.json")
        )
        old = measure("en", s, "neutral")
        new = measure("en", s, method)
        for i, (refs, a, b) in enumerate(zip(labels(s), control, packets, strict=True)):
            if not refs:
                continue
            diff = len(refs.intersection(b["IDs"])) - len(refs.intersection(a["IDs"]))
            outcome = new[sid, i][0] - old[sid, i][0]
            changes[(1 if diff > 0 else -1 if diff < 0 else 0, outcome)] += 1
    for sign, name in [(-1, "fewer"), (0, "same"), (1, "more")]:
        yield [
            method,
            name,
            sum(changes[sign, i] for i in (-1, 0, 1)),
            changes[sign, 1],
            changes[sign, -1],
        ]


def coverage(method):
    recall = []
    multi = []
    times = []
    for sample in samples:
        sid = sample["sample_id"]
        prompts = (
            read(root / f"{method}-{sid}.json")
            if method in ("guarded", "aware", *offline)
            and not Path(f".locomo/probes/probe-{method}-{sid}.json").exists()
            else read(Path(f".locomo/probes/probe-{method}-{sid}.json"))
        )
        tracked = (
            prompts
            if method in ("pruned", "retain")
            else read(root / f"{method}-{sid}.json")
        )
        for q, refs, t, p in zip(
            sample["qa"], labels(sample), tracked, prompts, strict=True
        ):
            assert t["Index"] == p["Index"] and t["Evidence"] == p["Evidence"]
            times.append(t["Micros"])
            if refs:
                score = len(refs.intersection(t["IDs"])) / len(refs)
                recall.append(score)
                if q["category"] == 1:
                    multi.append(score)
    return [
        method,
        len(recall),
        round(mean(recall) * 100, 2),
        sum(x == 1 for x in recall),
        len(multi),
        round(mean(multi) * 100, 2),
        sum(x == 1 for x in multi),
        round(median(times) / 1000, 2),
    ]


def costs():
    by_batch = Counter()
    usage = Counter()
    calls = Counter()
    for p in root.glob("*.log"):
        s = p.read_text()
        m = re.search(r"Accounted \$([0-9.]+)", s)
        if not m:
            assert "partial" in sys.argv, p
            continue
        key = p.stem.split("_")[0]
        by_batch[key] += float(m[1])
        assert by_batch[key] < 0.1, key
        v = key.split("-")[0]
        for provider, n, cost in re.findall(
            r"(luna|8b) (?:calls|batches)=(\d+).*?cost=\$([.0-9]+)", s
        ):
            tag = "qwen" if provider == "8b" else v
            usage[tag] += float(cost)
            calls[tag] += int(n)
    print(
        calls,
        usage,
        len(by_batch),
        max(by_batch.values()),
        sum(by_batch.values()),
        file=sys.stderr,
    )


if __name__ == "__main__":
    if "transitions" in sys.argv:
        writer = csv.writer(sys.stdout, lineterminator="\n")
        writer.writerow(["method", "cited_turns", "questions", "wins", "losses"])
        for v in methods[1:]:
            writer.writerows(transitions(v))
    elif "coverage" in sys.argv:
        writer = csv.writer(sys.stdout, lineterminator="\n")
        writer.writerow(
            "mode n recall complete multi_n multi_recall multi_complete median_ms".split()
        )
        for v in methods:
            writer.writerow(coverage(v))
    else:
        header()
        for v in methods:
            if "partial" in sys.argv and v != "neutral" and v not in sys.argv:
                continue
            rows = {}
            for sample in samples:
                rows.update(measure("en", sample, v))
            if v == "neutral":
                base = rows
                assert len(base) == 1986 and sum(r[0] for r in base.values()) == 1610
            report("en", v, rows, base)
        costs()
