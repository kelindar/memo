"""Read-only evidence, judge and retrieval audit on the full evaluation."""

from collections import Counter
from statistics import mean
from math import ceil
import run
import precision
import calibrate
import sqlite3
import hashlib
from documents import count

d = run.ROOT


def stats(ds, values):
    x = sorted(values)
    print(ds, len(x), round(mean(x), 2), x[ceil(0.95 * len(x)) - 1], max(x))
    if max(x) > 8000:
        raise ValueError(ds)


def support(folder):
    r = run.read(folder / "supportbench-single-dev.json")
    packets = run.read(folder / "source-packets.json")
    qs = {
        q["id"]: q
        for q in run.read(d.parent / "support/supportbench/supportbench.json")[
            "questions"
        ]
    }
    grades = {x["ID"]: x["Correct"] for x in r["rows"]}
    if set(qs) != set(packets) or set(qs) != set(grades):
        raise ValueError("incomplete")
    if not all(count(packets[x["ID"]]) == x["Tokens"] for x in r["rows"]):
        raise ValueError("mismatched packet")
    stats("support", map(count, packets.values()))
    print(Counter((qs[k]["category"], v) for k, v in grades.items()))
    return grades


def audit():
    f = d / "full"
    t = run.read(f / "dev-traces.json")
    for ds in ["longmemeval", "locomo"]:
        ids = run.read(f / "ids.json")[ds]
        stats(ds, [count(t[k]["Packet"]) for k in ids])
    db = sqlite3.connect("file:.locomo/responses.sqlite?mode=ro", uri=True)
    for ds in ["beam1M", "beam10M"]:
        stats(
            ds,
            [count(x["Packet"]) for x in run.read(f / (ds + "-traces.json")).values()],
        )
        prompts = {p for _, _, texts in calibrate.jobs(ds) for p in texts}
        stats(ds + " judge prompt", map(count, prompts))
        cached = sum(
            db.execute(
                "select count(*) from responses where key=?",
                (hashlib.sha256(("openai/gpt-6-luna\n" + t).encode()).hexdigest(),),
            ).fetchone()[0]
            for t in prompts
        )
        print("Full prompt cache matches", cached, len(prompts))
        if cached != len(prompts):
            raise ValueError("missing judge verdicts")
    db.close()
    logs = list((d / "logs").glob("rubric-*.log"))
    print(
        "rubric logs",
        len(logs),
        "truncation mentions",
        sum("truncat" in p.read_text().lower() for p in logs),
    )
    orig = (
        support(d / "audit")
        if (d / "audit/supportbench-single-dev.json").exists()
        else None
    )
    if run.read(d / "supportbench-single-dev.json").get("protocol") == "generic":
        new = support(d)
        if orig:
            print("old/new", Counter((orig[k], new[k]) for k in orig))
    for (c, _), r in zip(
        precision.cases(), run.read(d / "precision-plain.json")["rows"], strict=True
    ):
        if c["category"] == "Session" and not r["relevant"]:
            print(c["caseId"], c["expect"]["relevantBeliefs"], r["correct"])
    labels = run.read(d / "xquad-labels.json")
    cross = run.read(d / "cross-traces.json")
    regular = run.read(d / "xquad-traces.json")
    if len(cross) != 1440 or any(len(set(x["Top"])) != 10 for x in cross.values()):
        raise ValueError("incomplete cross-language results")
    total = sum(labels[k.split("<-", 1)[1]] in x["Top"] for k, x in cross.items())
    print("Cross-language hits", total, "/", len(cross))
    for query in ("en", "zh", "ar", "ru"):
        ids = [k for k in labels if k.startswith(query + "/")]
        print(
            query,
            [
                sum(
                    labels[k]
                    in (regular[k] if target == query else cross[target + "<-" + k])[
                        "Top"
                    ]
                    for k in ids
                )
                for target in ("en", "zh", "ar", "ru")
            ],
        )


if __name__ == "__main__":
    audit()
