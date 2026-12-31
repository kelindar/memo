"""Fail closed if any required dev measurement is missing or below target."""

from statistics import mean
from dev import split

from packets import trace_hash
import coverage_dev
import precision
import run
import xquad


def measurement(folder, name, fixture):
    result = run.read(folder / name)
    if result.get("trace") != trace_hash(folder, fixture):
        raise ValueError(f"Retrieval evidence changed. Replay {name}")
    return result


def checked_rows(result, ids):
    rows = result["rows"]
    if len(rows) != len(ids) or set(ids) != {x["ID"] for x in rows}:
        raise ValueError("incomplete or duplicate dev results")
    if any(not isinstance(x["Correct"], bool) for x in rows):
        raise ValueError("invalid grades")
    return {x["ID"]: x["Correct"] for x in rows}


def check(folder=None):
    root = run.ROOT
    folder = folder or root
    suffix = "full" if folder.name == "full" else "dev"
    dev = split(folder)
    checks = []

    def minimum(label, value, target):
        checks.append(value >= target)
        print("PASS" if checks[-1] else "FAIL", label, f"{value:.4f}", target)

    plain = run.read(root / "precision-plain.json")
    rows = plain["rows"]
    if plain["summary"]["trial"] != "plain" or len(rows) != 89:
        raise ValueError("expected plain recall")
    metrics = precision.retrieval_metrics(rows)
    minimum("Plain Recall", mean(r["correct"] for r in rows), 0.7)
    minimum("Active", metrics["active_passes"] / metrics["active"], 0.6)
    minimum("Precision", metrics["precision"], 0.7)
    checks.append(precision.passes(metrics))
    print("Nonempty sessions", metrics["nonempty_sessions"], "drift", metrics["drift"])
    checks.append(
        xquad.score(
            run.read(root / "xquad-labels.json"), run.read(root / "xquad-traces.json")
        )
    )
    traces = run.read(folder / "dev-traces.json")
    if set(traces) != set(dev["locomo"] + dev["longmemeval"]):
        raise ValueError("wrong trace IDs")
    recall = coverage_dev.evaluate(run.read(folder / "dev-labels.json"), traces)
    minimum("Session recall", recall["longmemeval"]["recall"], 0.90)
    for ds, threshold in [("locomo", 0.8), ("longmemeval", 0.85)]:
        truth = checked_rows(
            measurement(folder, f"{ds}-single-{suffix}.json", "dev"), dev[ds]
        )
        minimum(ds, mean(truth.values()), threshold)
        if ds == "longmemeval":
            minimum(
                "Abstention",
                mean(v for uid, v in truth.items() if uid.endswith("_abs")),
                0.8,
            )
    source = measurement(root, "supportbench-single-dev.json", "support")
    truth = checked_rows(source, dev["supportbench"])
    if not all(0 < r["Tokens"] <= 8000 for r in source["rows"]):
        raise ValueError("invalid evidence budget")
    minimum("SupportBench", mean(truth.values()), 0.82)
    questions = run.read(
        precision.ROOT.parent / "support/supportbench/supportbench.json"
    )["questions"]
    for name, n, threshold in [("exception", 36, 0.8), ("conflict", 26, 0.75)]:
        grades = [truth[q["id"]] for q in questions if q["category"] == name]
        if len(grades) != n:
            raise ValueError(name)
        minimum(name, mean(grades), threshold)
    for scale, threshold in [("1M", 0.45), ("10M", 0.35)]:
        scores = measurement(
            folder, f"beam{scale}-score-{suffix}.json", "beam" + scale
        )["scores"]
        expected = {uid for uid in dev["beam"] if uid.startswith(scale + "/")}
        if (
            len(expected)
            != ({"1M": 700, "10M": 200}[scale] if suffix == "full" else 60)
            or set(scores) != expected
            or not all(0 <= v <= 1 for v in scores.values())
        ):
            raise ValueError("invalid BEAM results")
        minimum("BEAM " + scale, mean(scores.values()), threshold)
    return all(checks)


if __name__ == "__main__":
    import argparse

    parser = argparse.ArgumentParser()
    parser.add_argument("--full", action="store_true")
    try:
        if not check(run.ROOT / "full" if parser.parse_args().full else None):
            raise SystemExit("Thresholds missed")
    except FileNotFoundError as e:
        raise SystemExit(f"Missing measurement {e.filename}") from None
