"""Paired XQuAD retrieval. Same question IDs and distractors in every language."""

import json
import subprocess
import sys
from dev import ROOT, key

LANGUAGES = ("en", "zh", "ar", "ru")
REV = "7d30520c717524000f0d9d2f9c10a069acd9d285"


def prepare(cross=False):
    folder = ROOT / "xquad"
    if (
        subprocess.check_output(
            ["git", "-C", str(folder), "rev-parse", "HEAD"], text=True
        ).strip()
        != REV
    ):
        raise ValueError("unexpected XQuAD version")
    subprocess.run(
        ["git", "-C", str(folder), "diff", "--quiet", "HEAD", "--", "*.json"],
        check=True,
    )
    labels = {}
    chosen = None
    banks = []
    name = "cross" if cross else "xquad"
    with (ROOT / f"bench/{name}.jsonl").open("w", encoding="utf8") as output:
        for lang in LANGUAGES:
            dataset = json.loads((folder / f"xquad.{lang}.json").read_bytes())
            paragraphs = [
                p for article in dataset["data"] for p in article["paragraphs"]
            ]
            groups = [sorted(x["id"] for x in p["qas"]) for p in paragraphs]
            if lang == "en":
                reference = groups
                chosen = set(sorted((min(g, key=key) for g in groups), key=key)[:120])
            if len(groups) != 240 or groups != reference:
                raise ValueError("translations not aligned")
            messages = []
            questions = {}
            for i, p in enumerate(paragraphs):
                messages.append(
                    dict(
                        id=str(i),
                        speaker="A",
                        text=p["context"],
                        at="2020-01-01T00:00:00Z",
                    )
                )
                for q in p["qas"]:
                    if q["id"] in chosen:
                        uid = lang + "/" + q["id"]
                        questions[uid] = q["question"]
                        labels[uid] = str(i)
            if len(questions) != 120:
                raise ValueError("incomplete translation")
            banks.append((lang, messages, questions))
        for lang, messages, questions in banks:
            if cross:
                questions = {
                    lang + "<-" + k: q
                    for other, _, queries in banks
                    if other != lang
                    for k, q in queries.items()
                }
            print(
                json.dumps(
                    dict(messages=[messages], queries=questions), ensure_ascii=False
                ),
                file=output,
            )
    if cross:
        return
    (ROOT / "bench/xquad-labels.json").write_text(json.dumps(labels))


def score(labels, traces):
    if set(labels) != set(traces):
        raise ValueError("incomplete retrieval")
    hits = {}
    for lang in LANGUAGES:
        subset = {k: v for k, v in labels.items() if k.startswith(lang + "/")}
        if len(subset) != 120 or any(
            len(traces[k]["Top"]) != 10 or len(set(traces[k]["Top"])) != 10
            for k in subset
        ):
            raise ValueError("expected 10 distinct results on each of 120 questions")
        hits[lang] = sum(v in traces[k]["Top"] for k, v in subset.items())
        print(
            lang,
            hits[lang],
            "/120",
            f"{hits[lang]/1.2:.2f}%",
            "drop",
            round((hits["en"] - hits[lang]) / 1.2, 2),
        )
    return all(hits["en"] - h <= 12 for h in hits.values())


if __name__ == "__main__":
    if sys.argv[1:] == ["score"]:
        if not score(
            *(
                json.loads((ROOT / f"bench/xquad-{part}.json").read_bytes())
                for part in ("labels", "traces")
            )
        ):
            raise SystemExit("Recall@10 drop exceeds ten points")
    else:
        prepare(sys.argv[1:] == ["cross"])
