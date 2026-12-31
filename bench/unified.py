"""Compare public Context windows with no side channels for policies or documents."""

import argparse
import json
from decimal import Decimal
from statistics import mean
import run
import documents
from readers import AUTHORITY


def check():
    d = run.ROOT
    t = run.read(d / "unified-traces.json")
    raw = run.read(d.parent / "support/supportbench/supportbench.json")
    data = run.read(d / "support.json")
    questions = raw["questions"]
    if set(t) != {q["id"] for q in questions} or len(t) != 114:
        raise ValueError("missing questions")
    with (d / "unified.jsonl").open(encoding="utf8") as f:
        users = {q["ID"]: q["User"] for q in data["Questions"]}
        for line in f:
            bank = json.loads(line)
            (owner,) = {users[uid] for uid in bank["queries"]}
            ids = {
                m.get("id", m.get("ID")) for group in bank["messages"] for m in group
            }
            expected = {m["ID"] for g in data["Users"][owner].values() for m in g}
            expected.update(str(i) for i in range(len(data["Manuals"])))
            expected.update(x["id"] for x in raw["exceptions"] if x["user"] == owner)
            if ids != expected:
                raise ValueError("wrong account contents")
    for width in ["balanced", *sorted(next(iter(t.values()))["Windows"], key=int)]:
        packets = {
            k: v["Packet"] if width == "balanced" else v["Windows"][width]
            for k, v in t.items()
        }
        lengths = [documents.count(s) for s in packets.values()]
        # Annotation IDs only enter the post-retrieval coverage report.
        approvals = [
            (q["id"], x.removeprefix("exception-").upper())
            for q in questions
            for x in q["sources"]
            if x.startswith("exception-")
        ]
        hits = sum(
            any(
                line.startswith("policy: ") and ticket in line
                for line in packets[uid].splitlines()
            )
            for uid, ticket in approvals
        )
        print(
            width,
            "bytes",
            round(mean(lengths)),
            max(lengths),
            "tokens, policy headers",
            hits,
            "/",
            len(approvals),
            flush=True,
        )
        if (
            max(lengths) <= 8000
            and max(len(s.encode()) for s in packets.values()) <= 8192
        ):
            yield width, packets


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("--trial", choices=["8192", "balanced", "authority"])
    p.add_argument("--budget", type=Decimal, default=Decimal(0))
    args = p.parse_args()
    n = args.budget
    if not n.is_finite() or not 0 <= n <= Decimal(".095") or n.as_tuple().exponent < -9:
        p.error("invalid budget")
    safe = dict(check())
    if args.trial:
        width = "balanced" if args.trial == "authority" else args.trial
        if width not in safe:
            p.error("unverified or over budget")
        documents.score(
            run.read(run.ROOT / "support.json"),
            safe[width],
            (
                AUTHORITY + "\n" + documents.READ
                if args.trial == "authority"
                else documents.READ
            ),
            n,
            f"unified-{args.trial}.json",
            "unified",
        )
