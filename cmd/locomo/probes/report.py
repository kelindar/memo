"""Audit probe traces and print paired results. Run from the repository root."""
from collections import Counter
import csv
import json
from pathlib import Path
import re
from statistics import median
import sys

import tiktoken

root = Path(".locomo/probes")
qa = Path(".locomo/qa")
enc = tiktoken.get_encoding("o200k_base")
dataset = json.loads(Path("locomo10.json").read_bytes())
categories = {(s["sample_id"], i): q["category"] for s in dataset for i, q in enumerate(s["qa"])}


def measure(name):
    variant = "library" if name == "base" else "probe-" + name
    packets = "base" if name.startswith("gate-") or name in ("prompt", "route", "retry", "select", "pair", "terra", "pilot") else name
    if name == "pilot":
        variant = "library"
    results, times, tokens = {}, [], []
    costs = Counter()
    repeats = set()
    second = 0
    spend = calls = changed = peak = 0
    for log in root.glob(name + "-*.log"):
        text = log.read_text(encoding="utf8")
        repeats.update((sid, int(i)) for sid, i in re.findall(r"retry (conv-\d+) (\d+)", text))
        batch = int(log.stem.removeprefix(name+"-").split("-")[0])
        costs[batch] += float(re.search(r"Accounted \$([\d.]+)", text)[1])
        assert costs[batch] < .10
        for n, cost in re.findall(r"calls=(\d+) cost=\$([\d.]+)", text):
            calls += int(n)
            spend += float(cost)
    for s in dataset:
        sid = s["sample_id"]
        source = json.loads((root / f"probe-{packets}-{sid}.json").read_bytes())
        base = json.loads((qa / f"trial-library-batch0-{sid}.trace").read_bytes())
        for batch in ([0] if name in ("base", "pilot", "route", "retry", "select", "pair") else range(1, 100, 10) if name == "terra" else range(1, 11)):
            path = qa / f"trial-{variant}-batch{batch}-{sid}.scores"
            scores = json.loads(path.read_bytes())
            trace = json.loads(path.with_suffix(".trace").read_bytes())
            for r, row in zip(scores, trace, strict=True):
                i = r["Index"]
                if name == "pilot" and i % 10:
                    continue
                key = sid, i
                assert r["ID"] == sid and r["Category"] == categories[key]
                assert key not in results and row["Index"] == i == source[i]["Index"]
                assert not batch or i % (100 if name == "terra" else 10) == batch - 1
                e = row["Evidence"]
                assert e == source[i]["Evidence"] and 0 < len(e.encode()) <= 8192
                peak = max(peak, len(e.encode()))
                changed += e != base[i]["Evidence"]
                times.append(source[i]["Micros"] / 1000)
                tokens.append(len(enc.encode_ordinary(e)))
                if key in repeats:
                    second += tokens[-1]
                results[key] = int(r["Correct"][0])
    expected = {k for k in categories if name not in ("pilot", "terra") or k[1] % 10 == 0}
    assert results.keys() == expected
    reference = baseline or results
    def group(cats):
        keys = [k for k in results if categories[k] in cats]
        correct = sum(results[k] for k in keys)
        return [correct, round(100 * correct / len(keys), 2),
                sum(results[k] > reference[k] for k in keys),
                sum(results[k] < reference[k] for k in keys)]
    allq = group(range(1, 6))
    std = group(range(1, 5))
    writer.writerow([name, len(results), *allq, *std, *[group([c])[1] for c in range(1, 6)],
                     changed, peak, round(sum(tokens)/len(tokens), 2), sum(tokens),
                     round(median(times), 2), round(sorted(times)[int(.95 * len(times))], 2),
                     calls, round(spend, 6), round(sum(costs.values()), 8), round(max(costs.values(), default=0), 8), len(repeats), round((sum(tokens)+second)/len(tokens),2)])
    return results


writer = csv.writer(sys.stdout, lineterminator="\n")
writer.writerow("name n correct overall gains losses std_correct standard std_gains std_losses multi temporal open single adversarial changed peak_bytes mean_tokens total_tokens median_ms p95_ms api_calls estimated_usd accounted_usd peak_batch_usd retries tokens_with_retries".split())
baseline = {}
baseline = measure("base")
for variant in sys.argv[1:] or "pilot terra prompt route retry select pair cross dialogue mmr time extract fan".split():
    measure(variant)
