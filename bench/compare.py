"""Compare two saved full QA reports by question ID without rebuilding or billing."""

import argparse
from collections import Counter
from run import ROOT, SIZES, TRIALS, read


def compare(reference, candidate):
    if reference["summary"]["dataset"] != candidate["summary"]["dataset"]:
        raise ValueError("dataset mismatch")
    ds = reference["summary"]["dataset"]
    left = {x["id"]: x for x in reference["rows"]}
    if len(left) != len(reference["rows"]) or len(left) != SIZES[ds][0]:
        raise ValueError("invalid control")
    groups = {}
    for x in candidate["rows"]:
        prev = left.pop(x["id"], None)
        if prev is None or x["category"] != prev["category"]:
            raise ValueError("misaligned question")
        keys = ["all", x["category"]]
        if ds == "locomo" and x["category"] != "5":
            keys.append("standard")
        for key in keys:
            a, b = prev["correct"], x["correct"]
            groups.setdefault(key, Counter()).update(
                n=1,
                reference=int(a),
                candidate=int(b),
                gain=int(b and not a),
                loss=int(a and not b),
            )
    if left:
        raise ValueError("incomplete comparison")
    return groups


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("reference", choices=TRIALS)
    parser.add_argument("candidate", choices=TRIALS)
    parser.add_argument("--dataset", choices=SIZES)
    args = parser.parse_args()
    for ds in SIZES:
        if args.dataset and args.dataset != ds:
            continue
        a, b = [
            read(ROOT / f"{ds}-{trial}.json")
            for trial in (args.reference, args.candidate)
        ]
        print(ds, args.reference, "->", args.candidate)
        for k, c in compare(a, b).items():
            print(
                f"{k}: {c['reference']}/{c['n']} -> {c['candidate']}/{c['n']} (+{c['gain']}/-{c['loss']})"
            )
