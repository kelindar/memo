"""Use identical frozen answers and per-criterion prompts for independent grading."""

import argparse
from pathlib import Path
import hashlib
from decimal import Decimal
from statistics import mean
import beam_score as b
import run
from dev import key, check_beam
from packets import generate, trace_hash


def jobs(ds):
    f = run.ROOT / "full"
    answers = run.read(f / f"{ds}-single-full.json")
    if answers["trace"] != trace_hash(f, ds):
        raise ValueError("mismatched trace")
    refs = run.read(f / "beam-rubrics.json")
    base = b.template()
    for x in answers["rows"]:
        uid = x["ID"]
        ordered = uid.split("/")[2] == "event_ordering"
        texts = b.prompts(x["Answer"], refs[uid], ordered, base)
        yield uid, (x["Answer"], refs[uid], ordered), texts


def calibration(budget):
    check_beam()
    data = {uid: (args, p) for uid, args, p in jobs("beam1M")}
    # Five questions per ability, rotating through all 35 conversations.
    conv = sorted({k.split("/")[1] for k in data}, key=key)
    abilities = sorted({k.split("/")[2] for k in data})
    ids = []
    for i, a in enumerate(abilities):
        for j in range(5):
            prefix = f"1M/{conv[(5*i+j)%35]}/{a}/"
            ids.append(min((k for k in data if k.startswith(prefix)), key=key))
    if len(set(ids)) != 50:
        raise ValueError("invalid sample")
    if ids != run.read(Path(__file__).with_name("calibration_ids.json")):
        raise ValueError("calibration slice changed")
    prompts = {
        hashlib.sha256(t.encode()).hexdigest(): t for uid in ids for t in data[uid][1]
    }
    print(len(prompts), "unique prompts", flush=True)
    old, _ = generate(prompts, "calibration-luna", Decimal(0), size=50)
    new, costs = generate(
        prompts, "calibration-terra", budget, size=12, judge="openai/gpt-6.1-terra"
    )
    scores = run.read(run.ROOT / "full/beam1M-score-full.json")["scores"]
    rows = []
    for uid in ids:
        args, texts = data[uid]
        a, c = [
            b.score(*args, [v[hashlib.sha256(t.encode()).hexdigest()] for t in texts])
            for v in (old, new)
        ]
        if a != scores[uid]:
            raise ValueError(uid)
        rows.append(dict(id=uid, luna=a, terra=c))
    pairs = [(x["luna"], x["terra"]) for x in rows]
    metrics = dict(
        exact=sum(a == c for a, c in pairs),
        threshold_half=sum((a >= 0.5) == (c >= 0.5) for a, c in pairs),
        mae=mean(abs(a - c) for a, c in pairs),
        luna=mean(a for a, c in pairs),
        terra=mean(c for a, c in pairs),
        usd=sum(c["usd"] for c in costs),
    )
    print(metrics)
    run.save(
        run.ROOT
        / ("beam-calibration.json" if budget else "beam-calibration-replay.json"),
        dict(metrics=metrics, rows=rows, costs=costs),
    )


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("--budget", type=Decimal, default=Decimal(0))
    n = p.parse_args().budget
    if not n.is_finite() or not 0 <= n <= Decimal(".095") or n.as_tuple().exponent < -9:
        p.error("invalid budget")
    calibration(n)
