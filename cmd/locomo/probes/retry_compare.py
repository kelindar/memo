"""Report paired reader, retry and final outcomes on the same question IDs."""

from pathlib import Path
import re
import json
import sys
from collections import Counter, defaultdict
import tiktoken

root = Path(".locomo/retry")
enc = tiktoken.get_encoding("o200k_base")
variants = ("completeness", "complement", "aggregate", "combined")
for name in (
    "preserve",
    "fusion",
    "volume",
    "reason",
    "check",
    "anchor",
    "panel",
    "ground",
    "count",
    "match",
):
    if "--" + name in sys.argv:
        variants = (name,)


def load(p):
    return json.loads(p.read_bytes())


def evaluate(ds, n, v):
    stats = defaultdict(Counter)
    costs = Counter()
    ids = set()
    answers = {}
    calls = 0
    for i in range(1, n + 1):
        key = f"{ds}-{i}"
        path = f"{key}.retry-{v}"
        inputs = load(root / (key + ".json"))
        control = load(root / (key + ".scores"))
        rows = load(root / (path + ".scores"))
        if v in ("complement", "combined"):
            comp = load(root / (key + ".complement"))
        if v in ("check", "anchor", "ground", "panel", "count", "match"):
            volume = load(root / (key + ".volume"))
            assert all(0 < len(volume[x["id"]].encode()) <= 8192 for x in inputs)
        if v in ("fusion", "volume"):
            fusion = load(root / (key + "." + v))
        if v in ("panel", "anchor", "ground", "count", "match"):
            anchor = load(root / (key + ".anchor"))
        if v == "preserve":
            turns = load(root / (key + ".turns"))
        for x, a, r in zip(inputs, control, rows, strict=True):
            id = x["id"]
            assert r["ID"] == a["ID"] == id and id not in ids
            ids.add(id)
            answers[id] = r
            if v in ("completeness", "combined"):
                assert r["Evidence"] in ("complete", "partial", "unsupported")
                retry = r["Evidence"] == "partial"
            elif v in ("fusion", "volume"):
                assert 0 < len(fusion[id].encode()) <= 8192
                retry = r["Abstain"]
            elif v in ("panel", "count", "match"):
                retry = bool(r["Second"])
            elif v == "check":
                retry = bool(r["Second"])
                assert retry == bool(r.get("RetryText"))
            elif v in ("reason", "anchor", "ground"):
                retry = r["Abstain"]
            else:
                assert (
                    r["Abstain"] == a["Abstain"]
                    and r["Answer"] == a["Answer"]
                    and r["FirstCorrect"] == a["FirstCorrect"]
                )
                retry = a["Abstain"]
            assert bool(r["Second"]) == retry and (
                retry or r["FinalCorrect"] == r["FirstCorrect"]
            )
            alt = comp[id] if v in ("complement", "combined") else x["alternate"]
            if v in ("fusion", "volume") and fusion[id] != x["packet"]:
                alt = x["packet"]
            if v in ("panel", "anchor", "ground", "count", "match"):
                alt = r.get("RetryText", anchor[id])
            if v == "check" and retry:
                alt = r["RetryText"]
            if v == "preserve" and retry:
                alt = r["RetryText"]
                assert 0 < r["SelectorBytes"] <= 8192
                seen = {t["ID"]: t for t in turns[id] if t["Seen"]}
                for kept in r.get("Kept", []):
                    t = seen[kept]
                    line = f"{t['Speaker']}: {t['Text']}\n"
                    assert line in x["packet"] and line in alt
            assert (
                0 < len(x["packet"].encode()) <= 8192 and 0 < len(alt.encode()) <= 8192
            )
            extra = len(enc.encode_ordinary(alt)) if retry else 0
            base, prev, first, final = map(
                int,
                (
                    x["baseline"],
                    a["FinalCorrect"],
                    r["FirstCorrect"],
                    r["FinalCorrect"],
                ),
            )
            labels = ["all", x["kind"]]
            if "Evidence" in r:
                labels.append(r["Evidence"])
            if ds == "locomo" and x["kind"] != "5":
                labels.append("standard")
            if "_abs" in id:
                labels.append("unanswerable")
            for k in labels:
                stats[k].update(
                    n=1,
                    production=base,
                    prior=prev,
                    first=first,
                    final=final,
                    retries=int(retry),
                    gain=int(final > prev),
                    loss=int(final < prev),
                    fixed=int(final > first),
                    broke=int(final < first),
                    extra=extra,
                    unflagged=int(not retry and not final),
                )
        logs = list(root.glob(path + "_*.log"))
        if v in ("fusion", "check"):
            logs.extend(root.glob(key + ".retry-facets_*.log"))
        for log in logs:
            t = log.read_text()
            costs[i] += float(re.search(r"Accounted \$([0-9.]+)", t)[1])
            calls += int(re.search(r"luna calls=(\d+)", t)[1])
    assert len(costs) == n and max(costs.values()) < 0.1
    assert (len(ids), stats["all"]["prior"], stats["all"]["production"]) == (
        (500, 439, 431) if ds == "longmemeval" else (1986, 1597, 1610)
    )
    print(ds, v, calls, round(sum(costs.values()), 7), round(max(costs.values()), 7))
    for k in ("all", "standard", "partial", "unsupported", "complete"):
        if k in stats:
            print(
                k,
                *[
                    stats[k][field]
                    for field in "n first final retries gain loss fixed broke unflagged".split()
                ],
            )
    (root / f"{ds}-{v}-summary.json").write_text(
        json.dumps(dict(stats=stats, costs=costs, calls=calls), indent=2)
    )
    return answers


for ds, n in (("longmemeval", 20), ("locomo", 40)):
    results = {}
    for v in variants:
        if (
            "--partial" in sys.argv
            and len(list(root.glob(f"{ds}-*.retry-{v}.scores"))) < n
        ):
            continue
        results[v] = evaluate(ds, n, v)
    if len(results) == 4:
        # Hindsight upper bounds only. No reference or score enters the reader.
        bounds = Counter()
        for i in range(1, n + 1):
            for prior in load(root / f"{ds}-{i}.scores"):
                a, b, c, d = [results[v][prior["ID"]] for v in variants]
                assert (a["Answer"], a["Evidence"], a["FirstCorrect"]) == (
                    d["Answer"],
                    d["Evidence"],
                    d["FirstCorrect"],
                )
                bounds["abstention"] += int(
                    prior["FirstCorrect"]
                    or any(r["FinalCorrect"] for r in (prior, b, c))
                )
                bounds["completeness"] += int(
                    a["FirstCorrect"] or a["FinalCorrect"] or d["FinalCorrect"]
                )
                bounds["any_variant"] += int(
                    any(r["FinalCorrect"] for r in (a, b, c, d))
                )
        print("Hindsight counts", dict(bounds))
