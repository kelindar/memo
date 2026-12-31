"""Freeze dev IDs using only source IDs and strata. No model calls or grades."""

from collections import defaultdict, Counter
import hashlib
import json
from pathlib import Path
import subprocess

ROOT = Path(".locomo")


def key(value):
    return hashlib.sha256(("memo-dev-v1/" + value).encode()).digest()


def sample(pairs, n):
    groups = defaultdict(list)
    for group, uid in pairs:
        groups[group].append(uid)
    total = sum(map(len, groups.values()))
    if not 0 < n <= total:
        raise ValueError("invalid sample size")
    sizes = {g: n * len(ids) // total for g, ids in groups.items()}
    ranked = sorted(groups, key=lambda g: (-(n * len(groups[g]) % total), g))
    for g in ranked[: n - sum(sizes.values())]:
        sizes[g] += 1
    return sorted(
        uid for g, ids in groups.items() for uid in sorted(ids, key=key)[: sizes[g]]
    )


BEAM = ROOT / "beam-src" / "chats"
BEAM_REV = "b2da22eac88bb0874c64665f13457eb99835774a"


def check_beam():
    git = ["git", "-C", str(BEAM.parent)]
    if (
        subprocess.check_output([*git, "rev-parse", "HEAD"], text=True).strip()
        != BEAM_REV
    ):
        raise ValueError("unexpected BEAM revision")
    subprocess.run(
        [*git, "diff", "--quiet", "HEAD", "--", "chats/1M", "chats/10M"], check=True
    )


def beam(full=False):
    check_beam()
    result = []
    for scale, count in [("1M", 35), ("10M", 10)]:
        rows = list((BEAM / scale).glob("*/topic.json"))
        if len(rows) != count:
            raise ValueError("incomplete BEAM split")
        groups = defaultdict(list)
        for path in rows:
            category = json.loads(path.read_bytes())["category"]
            domain = category if category in ("Coding", "Math") else "General"
            groups[domain].append(scale + "/" + path.parent.name)
        selected = (
            [cid for group in groups.values() for cid in group]
            if full
            else [
                min(groups[domain], key=key) for domain in ("General", "Coding", "Math")
            ]
        )
        for cid in selected:
            probes = json.loads(
                (BEAM / cid / "probing_questions/probing_questions.json").read_bytes()
            )
            if len(probes) != 10 or any(len(p) != 2 for p in probes.values()):
                raise ValueError("unexpected probe distribution")
            result.extend(
                f"{cid}/{ability}/{i}" for ability in probes for i in range(2)
            )
    return sorted(result)


def manifest(full=False):
    def read(p):
        return json.loads(Path(p).read_bytes())

    lme = read(ROOT / "lme.json")
    lm = sample(
        [
            ((h["question_type"], h["question_id"].endswith("_abs")), h["question_id"])
            for h in lme
        ],
        500 if full else 130,
    )
    del lme
    lc = sample(
        [
            ((h["sample_id"], q["category"]), f"{h['sample_id']}/{i}")
            for h in read("locomo10.json")
            for i, q in enumerate(h["qa"])
        ],
        1986 if full else 200,
    )
    support = sorted(
        q["id"]
        for q in read(ROOT / "support/supportbench/supportbench.json")["questions"]
    )
    return dict(supportbench=support, longmemeval=lm, locomo=lc, beam=beam(full))


def artifacts(full=False):
    root = ROOT / "bench"
    if not full:
        return root
    import check_dev

    if not check_dev.check():
        raise SystemExit("Development checks failed")
    folder = root / "full"
    folder.mkdir(exist_ok=True)
    return folder


def split(folder):
    path = (
        folder / "ids.json"
        if folder.name == "full"
        else Path(__file__).with_name("dev_ids.json")
    )
    return json.loads(path.read_bytes())


if __name__ == "__main__":
    ids = manifest()
    for ds, n in dict(supportbench=114, longmemeval=130, locomo=200, beam=120).items():
        if len(ids[ds]) != n or len(set(ids[ds])) != n:
            raise ValueError(ds)
    path = Path(__file__).with_name("dev_ids.json")
    data = json.dumps(ids, indent=2) + "\n"
    if path.exists() and path.read_text() != data:
        raise ValueError("dev split changed")
    path.write_text(data)
    print(Counter("/".join(q.split("/")[:2]) for q in ids["beam"]))
    print("abstention cases", sum(q.endswith("_abs") for q in ids["longmemeval"]))
