"""Compare controlled LoCoMo runs and replay Decisions policies without API calls."""
import json
from pathlib import Path


root = Path(".locomo")
qa = root / "qa"


def read(path):
    return json.loads(path.read_text(encoding="utf8"))


samples = read(Path("locomo10.json"))
keys = {(s["sample_id"], i): q["category"] for s in samples for i, q in enumerate(s["qa"])}
if len(keys) != 1986:
    raise ValueError("expected the full LoCoMo set")


def per_history(folder, name, suffix):
    data = {}
    for s in samples:
        history = s["sample_id"]
        values = read(folder / f"{name}-{history}.{suffix}")
        if len(values) != len(s["qa"]) or not all(values):
            raise ValueError(f"incomplete {name} for {history}")
        for i, value in enumerate(values):
            data[history, i] = value
    return data


def report(name, scores, sizes, retries=0):
    hits = sum(scores.values())
    standard = sum(hit for key, hit in scores.items() if keys[key] != 5)
    print(f"{name:22} {hits:4} {hits/len(keys):6.2%} {standard:5} {hits-standard:4}"
          f" {sum(sizes.values()) / len(keys):8.0f} {retries:5}")


def grid():
    scores, sizes = {}, {}
    print("method                 hits   rate   std  adv    bytes retry")
    for kib in (4, 8, 16, 36):
        methods = ["episodes", "sources", "turns"]
        for extra in ("hybrid", "fusion", "notes", "contextual", "distilled", "focused"):
            if (qa / f"locomo-{extra}-{kib}kib-10.scores").exists():
                methods.append(extra)
        for method in methods:
            name = f"{method}-{kib}kib"
            rows = read(qa / f"locomo-{name}-10.scores")
            scores[name] = {}
            for row in rows:
                key = row["ID"], row["Index"]
                hit, = row["Correct"]
                if keys[key] != row["Category"] or not isinstance(hit, bool) or key in scores[name]:
                    raise ValueError(f"invalid verdict {name} {key}")
                scores[name][key] = hit
            per_history(qa, name, "answers")
            context = f"fusion-{kib}kib" if method == "notes" else name
            sizes[name] = {key: len(t.encode()) for key, t in per_history(qa, context, "json").items()}
            if scores[name].keys() != keys.keys() or max(sizes[name].values()) > kib * 1024:
                raise ValueError(f"incomplete or oversized {name}")
            report(name, scores[name], sizes[name])
    return scores, sizes


def decisions(scores, sizes):
    routes = per_history(root, "decisions", "json")
    report("question only", {i: scores[v][i] for i, v in routes.items()},
           {i: sizes[v][i] for i, v in routes.items()})
    reviews = {(m,k): per_history(root, f"decisions-{m}-{k}kib", "json")
               for m,k in [("sources", 8), ("sources", 16), ("turns", 16)]}
    for method, start in [*reviews, ("sources", None)]:
        results, costs = {}, {}
        retries = 0
        for i, route in routes.items():
            k = start or (8 if route.endswith("-4kib") else 16)
            first = f"{method}-{k}kib"
            wide = f"{method}-36kib"
            action = reviews[method, k][i]
            if action not in ("expand", "keep", "refusal"):
                raise ValueError(action)
            expand = action == "expand"
            retries += expand
            results[i] = scores[wide if expand else first][i]
            costs[i] = sizes[first][i] + (sizes[wide][i] if expand else 0)
        report(f"{method} {start or '8/16'} -> 36", results, costs, retries)


def packing(mode="focused"):
    routes = per_history(root, f"decisions-{mode}-8kib", "json")
    scores = {}
    for name in ("library", "caption", "window"):
        trial = name if name == "library" else f"raw-next-{name}"
        rows = per_history(qa, f"trial-{trial}-batch0", "scores")
        if any((r["ID"], r["Index"]) != k for k, r in rows.items()):
            raise ValueError(f"misaligned {trial} scores")
        scores[name] = {k: r["Correct"][0] for k, r in rows.items()}
    baseline = scores["library"]
    selected = {k: scores[route][k] for k, route in routes.items()}
    for name in scores:
        chosen = [k for k in keys if routes[k] == name]
        gains = sum(selected[k] and not baseline[k] for k in chosen)
        losses = sum(baseline[k] and not selected[k] for k in chosen)
        print(f"{name}: {len(chosen)} selected, {gains} gains, {losses} losses")
    print(f"Decisions: {sum(selected.values())}/{len(keys)} ({sum(selected.values())/len(keys):.2%})")
    if mode == "consensus":
        answers = [per_history(qa, f"trial-{v}-batch0", "trace")
                   for v in ("library", "raw-next-caption", "raw-next-window")]
        votes = [k for k in keys if answers[0][k]["Answer"] != answers[1][k]["Answer"] == answers[2][k]["Answer"]]
        gains = sum(scores["window"][k] and not baseline[k] for k in votes)
        losses = sum(baseline[k] and not scores["window"][k] for k in votes)
        print(f"Always switch on agreement: {len(votes)} switches, {gains} gains, {losses} losses")


if __name__ == "__main__":
    matrix = grid()
    if (root / "decisions-conv-26.json").exists():
        decisions(*matrix)
