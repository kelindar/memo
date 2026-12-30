"""Compare the five 8 KiB LoCoMo trials from local traces (requires tiktoken)."""
import csv
import json
from pathlib import Path
import sys

import tiktoken

root = Path(".locomo/qa")
encoder = tiktoken.get_encoding("o200k_base")
questions = {
    (s["sample_id"], i): q["category"]
    for s in json.loads(Path("locomo10.json").read_bytes())
    for i, q in enumerate(s["qa"])
}


def load(variant):
    scores, tokens, sizes = {}, {}, []
    batches = [0] if variant == "library" else range(1, 11)
    for batch in batches:
        for sid in sorted({key[0] for key in questions}):
            path = root / f"trial-{variant}-batch{batch}-{sid}.scores"
            results = json.loads(path.read_bytes())
            traces = json.loads(path.with_suffix(".trace").read_bytes())
            for result, trace in zip(results, traces, strict=True):
                i = trace["Index"]
                key = sid, i
                assert key not in scores and (not batch or i % 10 == batch - 1)
                assert (result["ID"], result["Index"]) == key
                assert questions[key] == result["Category"]
                text = trace["Evidence"]
                sizes.append(len(text.encode()))
                scores[key] = int(result["Correct"][0])
                tokens[key] = len(encoder.encode_ordinary(text))
    assert scores.keys() == questions.keys() and max(sizes) <= 8192
    return scores, tokens, max(sizes)


writer = csv.writer(sys.stdout)
writer.writerow(["variant", "correct", "accuracy_pct", "standard", "multi_hop",
                 "temporal", "open_domain", "single_hop", "adversarial", "gains",
                 "losses", "mean_tokens", "standard_mean_tokens", "total_tokens", "max_bytes"])
standard = [k for k, category in questions.items() if category != 5]
for variant in ["library", "memori-facts", "memori-context", "memori-full", "memori-chunks"]:
    scores, tokens, peak = load(variant)
    if variant == "library":
        baseline = scores
    correct = sum(scores.values())
    by_category = [sum(scores[k] for k in questions if questions[k] == c) for c in range(1, 6)]
    writer.writerow([
        variant, correct, round(100 * correct / len(scores), 2), sum(by_category[:4]),
        *by_category, sum(scores[k] > baseline[k] for k in scores),
        sum(scores[k] < baseline[k] for k in scores), round(sum(tokens.values()) / len(tokens), 2),
        round(sum(tokens[k] for k in standard) / len(standard), 2), sum(tokens.values()), peak,
    ])
