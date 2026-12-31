"""PrecisionMemBench fixture adapter. Expectations never go to the retriever."""

import copy
import json
import re

from pathlib import Path

ROOT = Path(".locomo/bench")
SOURCE = Path(".locomo/pmb")
REV = "61a712a1754e7d27b6dee42da32a2c214b003ece"
USER = "test-user"


def load(name):
    return json.loads((SOURCE / "fixtures" / (name + ".json")).read_bytes())


def cases():
    seed = load("beliefs.seed")
    for case in load("retrieval.cases"):
        yield case, seed
    state = {b["_id"]: b for b in copy.deepcopy(seed)}
    for session in load("session-retrieval.cases"):
        for t in session["turns"]:
            yield dict(
                t,
                caseId=f"{session['caseId']}/{t['turnIndex']}",
                query=t["userMessage"],
                category="Session",
            ), list(state.values())
            if b := t.get("createBeliefAtTurn"):
                state[b["_id"]] = b
            if change := t.get("updateBeliefAtTurn"):
                aliases = state[change["beliefId"]]["aliases"]
                aliases.extend(a for a in change["addAliases"] if a not in aliases)


def view(case, seed):
    user = case.get("userId", USER)
    scoped = [
        b
        for b in seed
        if b["user_id"] == user
        and set(case["scope"]).intersection(b["scope"])
        and not b.get("resolved_at")
    ]
    active = [
        b for b in scoped if not b.get("superseded_by") and b["type"] != "open_question"
    ]
    pinned = [b["_id"] for b in active if b["pinned"]]
    questions = [
        b["_id"] for b in scoped if b["pinned"] and b["type"] == "open_question"
    ]
    budget = case.get("budget", {})
    cap = budget.get("maxBeliefs", 20)
    records = [b for b in active if not b["pinned"]] if len(pinned) < cap else []
    return (
        pinned[:cap],
        questions[: budget.get("maxQuestions", 15)],
        records,
        max(0, cap - len(pinned)),
    )


def text(b):
    return " ".join(
        filter(
            None,
            [b["canonical_name"], *b["aliases"], b["content"], b.get("why_it_matters")],
        )
    )


def prepare(plain=False):
    rows = []
    for c, seed in cases():
        _, _, records, _ = view(c, seed)
        row = dict(ID=c["caseId"], Query=c["query"])
        if plain:
            row["Records"] = [
                dict(ID=b["_id"], Speaker="record", Text=b["content"]) for b in records
            ]
        else:
            row["Names"] = {
                b["_id"]: [b["canonical_name"], *b["aliases"]] for b in records
            }
            row["Records"] = [
                dict(ID=b["_id"], Speaker=b["type"], Text=text(b)) for b in records
            ]
        rows.append(row)
    if len(rows) != 89 or len({x["ID"] for x in rows}) != 89:
        raise ValueError("unexpected fixture set")
    (ROOT / ("plain.json" if plain else "precision.json")).write_text(json.dumps(rows))


def tokens(s):
    return " ".join(re.findall(r"[^\W_]+", s.casefold()))


def named(query, b):
    hay = " " + tokens(query) + " "
    return any(
        " " + tokens(a) + " " in hay
        for a in [b["canonical_name"], *b["aliases"]]
        if tokens(a)
    )


def near(a, b):
    # One insertion, deletion, substitution or adjacent transposition.
    if min(len(a), len(b)) < 4 or a[:2] != b[:2] or abs(len(a) - len(b)) > 1:
        return False
    if len(a) > len(b):
        a, b = b, a
    i = next((i for i, (x, y) in enumerate(zip(a, b)) if x != y), len(a))
    if len(a) != len(b):
        return a[i:] == b[i + 1 :]
    return (
        a[i + 1 :] == b[i + 1 :]
        or a[i : i + 2] == b[i : i + 2][::-1]
        and a[i + 2 :] == b[i + 2 :]
    )


def fuzzy(query, b):
    return named(query, b) or any(
        near(word, tokens(a))
        for word in tokens(query).split()
        for a in [b["canonical_name"], *b["aliases"]]
        if len(tokens(a).split()) == 1
    )


def errors(expect, pinned, questions, relevant, persona):
    failures = []
    rb = expect.get("relevantBeliefs", {})
    union = set(pinned + relevant)
    for name, ids in [
        ("pinnedFacts", set(pinned)),
        ("openQuestions", set(questions)),
        ("relevantBeliefs", union),
    ]:
        rule = expect.get(name, {})
        for k in ["mustInclude", "shouldInclude"]:
            failures.extend(
                f"missing {name} {i}" for i in sorted(set(rule.get(k, [])) - ids)
            )
        failures.extend(
            f"forbidden {name} {i}"
            for i in sorted(set(rule.get("mustExclude", [])) & ids)
        )
    if "shouldOnlyInclude" in rb:
        required = set(rb["shouldOnlyInclude"])
        failures.extend("missing " + i for i in sorted(required - set(relevant)))
        failures.extend("extra " + i for i in sorted(set(relevant) - required))
    if not rb.get("minCount", 0) <= len(relevant) <= rb.get("maxCount", len(relevant)):
        failures.append("count")
    for a, b in rb.get("orderedBefore", []):
        if (
            a not in relevant
            or b not in relevant
            or relevant.index(a) >= relevant.index(b)
        ):
            failures.append(f"order {a} before {b}")
    pp = expect.get("personaPrelude", {})
    if (
        pp.get("nonEmpty")
        and not persona
        or pp.get("isNull")
        and persona
        or any(s not in persona for s in pp.get("contains", []))
        or any(s in persona for s in pp.get("mustNotContain", []))
    ):
        failures.append("persona")
    failures.extend(
        "noise " + i
        for i in expect.get("noiseCheck", {}).get("mustNotSurface", [])
        if i in union
    )
    return failures


def score(mode):
    source = (SOURCE / "src/retrieval.external.eval.test.ts").read_text(encoding="utf8")
    persona = re.search(r'universal:\s*"([^"]+)"', source)[1]
    filename = (
        "plain-ranked.json"
        if mode in ("plain", "selected", "plain-top1")
        else "ranked.json"
    )
    rows = json.loads((ROOT / filename).read_bytes())
    results = []
    for (c, seed), r in zip(cases(), rows, strict=True):
        if c["caseId"] != r["ID"]:
            raise ValueError("misaligned case")
        p, q, records, limit = view(c, seed)
        index = {b["_id"]: b for b in records}
        hits = r["Ranked"] or []
        if (
            not set(hits) <= set(index)
            or len(hits) != len(set(hits))
            or (hits and not c["query"].strip())
        ):
            raise ValueError("duplicate or out-of-scope results")
        if mode in ("lookup", "selected"):
            selected = r["Selected" if mode == "selected" else "Lookup"] or []
            if len(set(selected)) != len(selected) or not set(selected) <= (
                set(hits) if mode == "selected" else set(index)
            ):
                raise ValueError("duplicate or out-of-scope lookup result")
            hits = selected
        elif mode == "fuzzy":
            hits = [k for k in hits if fuzzy(c["query"], index[k])]
        elif mode == "aliases":
            hits = [k for k in hits if named(c["query"], index[k])]
        elif mode in ("top1", "plain-top1"):
            hits = hits[:1]
        elif mode not in ("recall", "plain"):
            raise ValueError(mode)
        expanded = list(hits)
        for k in hits:
            for participant in index[k].get("participants", []):
                if participant in index and participant not in expanded:
                    expanded.append(participant)
        relevant = expanded[:limit]
        prelude = persona if c.get("userId", USER) == USER else ""
        fail = errors(c["expect"], p, q, relevant, prelude)
        results.append(
            dict(
                id=r["ID"],
                category=c["category"],
                correct=not fail,
                failures=fail,
                pinned=p,
                questions=q,
                relevant=relevant,
                recall_us=r["LookupMicros" if mode == "lookup" else "Micros"],
            )
        )
    return results


def retrieval_metrics(rows):
    """Mirror the pinned external evaluator. Empty session returns earn no drift credit."""
    pinned = {
        b["_id"] for b in load("beliefs.seed") if b["pinned"] and b["user_id"] == USER
    }
    active = passed = sessions = 0
    precision_sum = drift_sum = 0.0
    for (case, _), row in zip(cases(), rows, strict=True):
        if case["caseId"] != row["id"]:
            raise ValueError("misaligned metrics")
        rule = case["expect"].get("relevantBeliefs", {})
        gold = set(rule.get("shouldOnlyInclude", rule.get("mustInclude", [])))
        ids = set(row["relevant"])
        if case["category"] == "Session":
            if ids:
                sessions += 1
                hits = gold.intersection(ids.union(row["pinned"]))
                drift_sum += 1 - len(hits) / len(ids)
            continue
        if "shouldOnlyInclude" not in rule:
            gold -= pinned
        if gold:
            active += 1
            passed += int(row["correct"])
            precision_sum += len(ids & gold) / max(1, len(ids))
    if active != 43:
        raise ValueError("unexpected active case count")
    return dict(
        active=active,
        active_passes=passed,
        precision=precision_sum / active,
        nonempty_sessions=sessions,
        drift=drift_sum / sessions if sessions else None,
    )


def passes(metrics):
    return (
        metrics["active_passes"] >= 0.60 * metrics["active"]
        and metrics["precision"] >= 0.70
        and metrics["nonempty_sessions"] > 0
        and metrics["drift"] <= 0.15
    )
