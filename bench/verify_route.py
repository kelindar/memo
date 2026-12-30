"""Offline verification of the three route packets against fresh Table indexes."""

import argparse
import json
import os
import subprocess
import sys
from pathlib import Path

root = Path(".locomo/retry")
out = Path(".locomo/bench")
out.mkdir(parents=True, exist_ok=True)
suffix = ".exe" if os.name == "nt" else ""
exe = out / ("verify-route" + suffix)
flags = ["-read", "-openai", "-kib", "8", "-budget", "0"]


def run(*args):
    result = subprocess.run(
        args, env=dict(os.environ, ASSOC_CENTERS="redundancy"), capture_output=True
    )
    if result.returncode:
        raise RuntimeError((result.stdout + result.stderr)[-900:])
    if args[0] == exe and (
        b"luna calls=0" not in result.stdout or b"batches=0" not in result.stdout
    ):
        raise RuntimeError("unexpected API use")


def read(p):
    return json.loads(p.read_bytes())


parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument(
    "--adaptive",
    action="store_true",
    help="rebuild adaptive packets instead of the three routed views",
)
parser.add_argument(
    "--prepare",
    action="store_true",
    help="write adaptive packets instead of checking them",
)
args = parser.parse_args()
if args.prepare and not args.adaptive:
    parser.error("--prepare needs --adaptive")
modes = [["--adaptive"]] if args.adaptive else [["--volume"], ["--anchor"], []]
if not args.adaptive:
    run("go", "build", "-o", exe, "./cmd/locomo")
    for ds, n in [("locomo", 40), ("longmemeval", 20)]:
        for i in range(1, n + 1):
            dest = out / "verify-plans.json"
            run(
                exe,
                *flags,
                "-dataset",
                ds,
                "-focus-trial",
                "retry-facets",
                "-trial-batch",
                str(i),
                "-bench-output",
                dest,
            )
            if read(dest) != read(root / f"{ds}-{i}.retry-facets.scores"):
                raise ValueError(f"plan changed for {ds} batch {i}")
        print(ds, "verified plans", flush=True)

for ds in ["locomo", "longmemeval"]:
    opts = (
        ["-mode", "focused", "-qwen", "-n", "0", "-focus-trial", "assoc-build"]
        if ds == "locomo"
        else ["-dataset", ds]
    )
    for mode in modes:
        cmd = [sys.executable, "cmd/locomo/probes/facets.py", ds, *mode]
        run(*cmd)
        run(
            "go",
            "build",
            "-overlay=.locomo/retry/fusion.json",
            "-o",
            exe,
            "./cmd/locomo",
        )
        run(exe, *flags, *opts, "-trial-batch", "0")
        run(*cmd, "--collect", *([] if args.prepare else ["--verify"]))
        print(
            ds,
            mode or ["fusion"],
            "prepared" if args.prepare else "verified",
            flush=True,
        )
