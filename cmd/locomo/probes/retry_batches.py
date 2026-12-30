"""Run disjoint full-benchmark batches. Count earlier reservations on resume."""

from pathlib import Path
import concurrent.futures as cf
import re
import subprocess
import sys
import threading

root = Path(".locomo/retry")


stop = threading.Event()


def run(item):
    if stop.is_set():
        return 1
    ds, i, v = item
    name = f"{ds}-{i}.retry-{v}"
    if (root / (name + ".scores")).exists():
        return 0
    logs = list(root.glob(name + "_*.log"))
    attempt = len(logs)
    if v in ("fusion", "check"):
        logs.extend(root.glob(f"{ds}-{i}.retry-facets_*.log"))
    spent = sum(
        float(re.search(r"Accounted \$([\d.]+)", p.read_text())[1]) for p in logs
    )
    limit = 0.095 - spent
    assert limit > 0
    with (root / f"{name}_{attempt}.log").open("xb") as log:
        ret = subprocess.run(
            [
                root / "variants.exe",
                "-dataset",
                ds,
                "-focus-trial",
                "retry-" + v,
                "-read",
                "-openai",
                "-trial-batch",
                str(i),
                "-kib",
                "8",
                "-budget",
                f"{limit:.9f}",
            ],
            stdout=log,
            stderr=log,
        )
    if ret.returncode:
        stop.set()
    print(name, ret.returncode, flush=True)
    return ret.returncode


items = [
    (ds, i, v)
    for v in sys.argv[1:]
    if not v.startswith("--")
    for ds, n in [("longmemeval", 20), ("locomo", 40)]
    if not any(arg.startswith("--dataset=") for arg in sys.argv)
    or f"--dataset={ds}" in sys.argv
    for i in range(1, n + 1)
]
with cf.ThreadPoolExecutor(2) as pool:
    sys.exit(any(list(pool.map(run, items))))
