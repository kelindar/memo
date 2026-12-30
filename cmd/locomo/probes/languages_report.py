"""Report the language ablation from trace files and check every scored packet."""

import csv
import json
import random
import re
from collections import Counter
from functools import lru_cache
from pathlib import Path
from statistics import median
import sys
import tiktoken

work = Path(".locomo/lang")
qa = Path(".locomo/qa")
enc = tiktoken.get_encoding("o200k_base")
variants = ["langbase", "neutral", "uax", "simple", "spread"]


@lru_cache(maxsize=12000)
def tokens(text):
    return len(enc.encode_ordinary(text))


def read(path):
    return json.loads(path.read_bytes())


def measure(lang, sample, variant):
    sid = ("" if lang == "en" else lang + "-") + sample["sample_id"]
    packets = read(Path(f".locomo/probes/probe-{variant}-{sid}.json"))
    control = lang == "en" and variant == "langbase"
    name = "library" if control else "probe-" + variant
    out = {}
    path = qa / f"trial-{name}-batch0-{sid}.scores"
    for r, trace in zip(read(path), read(path.with_suffix(".trace")), strict=True):
        i = r["Index"]
        assert r["ID"] == sid
        assert i not in out and i == trace["Index"] == packets[i]["Index"]
        assert r["Category"] == sample["qa"][i]["category"]
        e = trace["Evidence"]
        assert packets[i]["Evidence"] == e and 0 < len(e.encode()) <= 8192
        out[i] = (int(r["Correct"][0]), e, packets[i]["Micros"] / 1000, r["Category"])
    assert len(out) == len(packets) == len(sample["qa"])
    return {(sid, i): v for i, v in out.items()}


def report(label, variant, rows, ref):
    def score(cats):
        keys = [k for k, r in rows.items() if r[3] in cats]
        hits = sum(rows[k][0] for k in keys)
        return [
            hits,
            round(100 * hits / len(keys), 2) if keys else "",
            sum(rows[k][0] > ref[k][0] for k in keys),
            sum(rows[k][0] < ref[k][0] for k in keys),
        ]

    interval = ["", ""]
    if label in ("en", "zh", "vs Decisions", "vs conservative"):
        # Resample histories together to retain within-conversation dependence.
        histories = sorted({k[0] for k in rows})
        diffs = []
        for sid in histories:
            std = [k for k, r in rows.items() if k[0] == sid and r[3] != 5]
            diffs.append((sum(rows[k][0] - ref[k][0] for k in std), len(std)))
        rng = random.Random(42)
        distribution = []
        for _ in range(10000):
            x, y = zip(*rng.choices(diffs, k=len(histories)))
            distribution.append(100 * sum(x) / sum(y))
        distribution.sort()
        interval = [round(distribution[i], 2) for i in (250, 9749)]
    times = sorted(r[2] for r in rows.values())
    writer.writerow(
        [
            label,
            variant,
            len(rows),
            *score(range(1, 6)),
            *score(range(1, 5)),
            *[score([c])[1] for c in range(1, 6)],
            sum(r[1] != ref[k][1] for k, r in rows.items()),
            max(len(r[1].encode()) for r in rows.values()),
            round(sum(tokens(r[1]) for r in rows.values()) / len(rows), 2),
            round(median(times), 2),
            round(times[int(0.95 * len(times))], 2),
            *interval,
        ]
    )


writer = csv.writer(sys.stdout, lineterminator="\n")


def header():
    writer.writerow(
        "corpus variant n correct overall gains losses standard_correct standard standard_gains standard_losses multi temporal open single adversarial changed peak_bytes mean_tokens median_ms p95_ms std_delta_low std_delta_high".split()
    )


if __name__ == "__main__":
    header()
    for lang in sys.argv[1:] or ["en", "zh", "mlqa"]:
        data = read(Path("locomo10.json") if lang == "en" else work / f"{lang}.json")
        base = {}
        for v in variants:
            rows = {}
            for s in data:
                group = measure(lang, s, v)
                if lang == "mlqa":
                    report(s["sample_id"], v, group, group if v == "langbase" else base)
                rows.update(group)
            if v == "langbase":
                base = rows
            report(lang, v, rows, base)
    costs = Counter()
    calls = Counter()
    usage = Counter()
    for p in work.glob("*.log"):
        log = p.read_text(encoding="utf8")
        key = p.stem.split("-r")[0]
        if "Accounted" not in log and len(sys.argv) > 1:
            continue
        costs[key] += float(re.search(r"Accounted \$([0-9.]+)", log)[1])
        assert costs[key] < 0.10, key
        for model, cost in re.findall(r"(luna|8b).*?cost=\$([.0-9]+)", log):
            usage[model] += float(cost)
        calls["Luna"] += int(re.search(r"luna calls=(\d+)", log)[1])
        calls["Qwen"] += int(re.search(r"8b batches=(\d+)", log)[1])
    print(
        usage,
        calls,
        len(costs),
        sum(costs.values()),
        max(costs.values()),
        file=sys.stderr,
    )
