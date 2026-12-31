"""Shard a frozen missing-input list by byte size, with cumulative budget logs."""

import argparse
import hashlib
import json
from decimal import Decimal

from run import ROOT, invoke


def batches(texts, limit=10_000_000):
    batch = []
    size = 0
    for s in texts:
        length = len(s.encode())
        if not s or length > 26000:
            raise ValueError("unbounded input")
        if size + length > limit and batch:
            yield batch
            batch = []
            size = 0
        size += length
        batch.append(s)
    if batch:
        yield batch


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument(
        "fixture",
        choices=("dev", "beam", "beam1M", "beam10M", "xquad", "support", "unified"),
    )
    parser.add_argument("--batch", type=int, default=0)
    parser.add_argument("--budget", type=Decimal, default=Decimal(0))
    parser.add_argument("--full", action="store_true")
    args = parser.parse_args()
    if (
        not args.budget.is_finite()
        or not 0 <= args.budget <= Decimal(".095")
        or args.budget.as_tuple().exponent < -9
        or args.batch < 0
    ):
        parser.error("choose a nonnegative batch and a budget up to .095")
    from dev import artifacts

    texts = (
        json.loads((artifacts(args.full) / f"{args.fixture}-missing.vec").read_bytes())
        or []
    )
    for i, batch in enumerate(batches(texts), 1):
        if args.batch and i != args.batch:
            continue
        data = json.dumps(batch, ensure_ascii=False).encode()
        name = "vectors-" + hashlib.sha256(data).hexdigest()
        print(i, len(batch), name[:20], flush=True)
        if args.batch:
            path = ROOT / (name + ".vec")
            path.write_bytes(data)
            print(
                invoke(
                    name,
                    args.budget,
                    ["-dataset", "vectors", "-bench-output", str(path)],
                ),
                flush=True,
            )
            return
    if args.batch:
        parser.error("no such batch")


if __name__ == "__main__":
    main()
