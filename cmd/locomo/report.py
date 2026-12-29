"""Recompute answer tables, paired differences and LoCoMo token F1 from saved runs."""
from collections import Counter, defaultdict
from functools import lru_cache
import json
from pathlib import Path
import random
import re
from statistics import mean
import string

from nltk.stem import PorterStemmer

root = Path(".locomo/qa")
modes = ["turns", "chunks", "episodes", "full"]
stemmer = PorterStemmer()
punctuation = str.maketrans("", "", string.punctuation)


@lru_cache(maxsize=50000)
def tokens(text):
    words = re.sub(r"\b(a|an|the|and)\b", " ", text.lower().translate(punctuation)).split()
    return Counter(map(stemmer.stem, words))


def f1(prediction, gold):
    a, b = tokens(prediction), tokens(gold)
    shared = (a & b).total()
    return 2 * shared / (a.total() + b.total()) if shared else 0


def token_score(q, prediction):
    gold = str(q["answer"])
    if q["category"] == 3:
        gold = gold.partition(";")[0]
    if q["category"] == 1:
        return mean(max(f1(p, g) for p in prediction.split(",")) for g in gold.split(","))
    return f1(prediction, gold)


def table_row(name, scores):
    cells = [f"{mean(values):.1%}" for values in zip(*scores, strict=True)]
    print("|", " | ".join([name, str(len(scores)), *cells]), "|")


def differences(rows, left, right):
    # Resample whole dialogues to preserve dependence between their questions.
    groups = defaultdict(list)
    for row in rows:
        a, b = row["Correct"][left], row["Correct"][right]
        groups[row["ID"]].append(int(a) - int(b))
    groups = [(sum(g), len(g)) for g in groups.values()]
    rng = random.Random(42)
    deltas = []
    for _ in range(10000):
        draws = rng.choices(groups, k=len(groups))
        deltas.append(sum(d for d, _ in draws) / sum(n for _, n in draws))
    deltas.sort()
    print(modes[left], "minus", modes[right], "95% paired interval", f"{deltas[250]:+.1%}", f"{deltas[9749]:+.1%}")


def contexts(rows):
    for column, mode in enumerate(modes):
        lengths = []
        clipped = []
        cache = {}
        for row in rows:
            name = row["ID"]
            if name not in cache:
                cache[name] = json.loads((root / f"{mode}-{name}.json").read_text(encoding="utf8"))
            text = cache[name][0 if mode == "full" else row["Index"]]
            lengths.append(len(text.encode()))
            if mode != "full" and text and not text.endswith("\n"):
                clipped.append(row["Correct"][column])
        print(mode, "mean bytes", round(mean(lengths)), "clipped", len(clipped), "correct among clipped", sum(clipped))


if __name__ == "__main__":
    print("| Benchmark | n | Turns | Chunks | Episodes | Full |")
    print("|---|---:|---:|---:|---:|---:|")
    for dataset, expected in [("locomo", 1986), ("oracle", 60), ("convo", 60)]:
        size = 10 if dataset == "locomo" else 60
        rows = json.loads((root / f"{dataset}-{size}.scores").read_text())
        for row in rows:
            if len(row["Correct"]) == 5:
                del row["Correct"][3]  # Historical reports included a fourth baseline before full context.
            assert len(row["Correct"]) == len(modes)
        assert len(rows) == len({(r["ID"], r["Index"]) for r in rows}) == expected
        table_row(dataset, [row["Correct"] for row in rows])
        if dataset == "locomo":
            standard = [row for row in rows if row["Category"] != 5]
            table_row("LoCoMo categories 1–4", [row["Correct"] for row in standard])
            for cat in range(1, 6):
                table_row(f"LoCoMo {cat}", [row["Correct"] for row in rows if row["Category"] == cat])
    scores = []
    for sample in json.loads(Path("locomo10.json").read_text(encoding="utf8")):
        answers = [json.loads((root / f"{m}-{sample['sample_id']}.answers").read_text(encoding="utf8")) for m in modes]
        for i, q in enumerate(sample["qa"]):
            if q["category"] != 5:
                scores.append([token_score(q, a[i]) for a in answers])
    table_row("LoCoMo token F1, categories 1–4", scores)
    for other in (0, 1, 3):
        differences(standard, 2, other)
    contexts(standard)
