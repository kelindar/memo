"""Text-only SupportBench using the pinned AMB scenario and grading prompt."""

import ast
import hashlib
import json
import subprocess
import sys
from pathlib import Path

from precision import ROOT

DATA = "4328f0ffc8ddf895efb3e3262df06adaaf0704d0"
AMB = "f98e7c5a78f61a1f63fbfde71189f4d21dfcfbf2"


def checkout(folder, url, rev, path, fetch):
    repo = Path(".locomo") / folder
    if not repo.exists():
        if not fetch:
            raise ValueError("Run supportbench --fetch to install the pinned data")
        subprocess.run(["git", "init", str(repo)], check=True)
        subprocess.run(
            ["git", "-C", str(repo), "remote", "add", "origin", url], check=True
        )
    git = ["git", "-C", str(repo)]
    if fetch and not (repo / path).exists():
        subprocess.run(
            [*git, "fetch", "--depth=1", "--filter=blob:none", "origin", rev],
            check=True,
        )
        subprocess.run(
            [*git, "sparse-checkout", "set", "--no-cone", "/" + path], check=True
        )
        subprocess.run([*git, "checkout", "--detach", rev], check=True)
    if subprocess.check_output([*git, "rev-parse", "HEAD"], text=True).strip() != rev:
        raise ValueError(f"Wrong revision in {repo}")
    subprocess.run([*git, "diff", "--quiet", "HEAD", "--", path], check=True)
    return repo / path


def pages(manual, directory):
    pdf = directory / manual["filename"]
    digest = hashlib.sha256(pdf.read_bytes()).hexdigest()
    if digest != manual["sha256"]:
        raise ValueError("SupportBench manual checksum mismatch")
    cache = ROOT / (digest + ".blocks.json")
    if not cache.exists():
        sys.path.insert(0, str(ROOT / "python"))
        import pymupdf

        content = []
        with pymupdf.open(pdf) as doc:
            for page in doc:
                # Omit running headers and footers in the page margins.
                blocks = page.get_text("blocks")
                content.append(
                    " ".join(
                        " ".join(b[4].split())
                        for b in blocks
                        if 35 < b[1] < page.rect.height - 42 and len(b[4].strip()) > 1
                    )
                )
        cache.write_text(json.dumps(content), encoding="utf8")
    return json.loads(cache.read_bytes())


def windows(text):
    # Overlap at page-local boundaries. Bound unsegmented script runs too.
    words = [w[i : i + 160] for w in text.split() for i in range(0, len(w), 160)]
    for start in range(0, len(words), 80):
        yield " ".join(words[start : start + 110])
        if start + 110 >= len(words):
            break


def prepare(fetch):
    path = checkout(
        "support",
        "https://github.com/hindsightai/hindsight-datasets.git",
        DATA,
        "supportbench",
        fetch,
    )
    module = checkout(
        "amb",
        "https://github.com/hindsightai/agent-memory-benchmark.git",
        AMB,
        "src/memory_bench/dataset/supportbench.py",
        fetch,
    )
    prompt = next(
        ast.literal_eval(n.value)
        for n in ast.parse(module.read_bytes()).body
        if isinstance(n, ast.Assign)
        and getattr(n.targets[0], "id", "") == "_JUDGE_PROMPT"
    )
    s = json.loads((path / "supportbench.json").read_bytes())
    docs = []
    count = 0
    for m in s["manuals"]:
        for i, text in enumerate(pages(m, path), 1):
            count += 1
            for part in windows(text):
                docs.append(dict(Label=f"{m['id']} p.{i}", Text=part))
    if count != 837 or len(s["users"]) != 20 or len(s["questions"]) != 114:
        raise ValueError("Incomplete SupportBench scenario")
    users = {}
    for uid, u in s["users"].items():
        streams = {}
        for chat in u["chats"]:
            streams[chat["id"]] = [
                dict(
                    ID=f"{chat['id']}/{i:03}", Speaker=speaker, Text=text, At=chat["at"]
                )
                for i, (speaker, text) in enumerate(chat["turns"])
            ]
        users[uid] = streams
    register = {}
    for uid, u in s["users"].items():
        notes = "\n".join(exc["text"] for exc in s["exceptions"] if exc["user"] == uid)
        register[uid] = (
            f"As of {s['asked_at']} for {u['name']}\nApproved policy register:\n{notes}"
        )
    if (
        sum(len(u["chats"]) for u in s["users"].values()) != 260
        or len(s["exceptions"]) != 35
    ):
        raise ValueError("Incomplete SupportBench history")
    questions = [
        dict(ID=q["id"], User=q["user"], Question=q["question"]) for q in s["questions"]
    ]
    payload = dict(
        Context=s["agent_context"],
        Manuals=docs,
        Register=register,
        Users=users,
        Questions=questions,
        Judge=prompt,
        References={
            q["id"]: dict(Gold=q["gold"], Trap=q["must_not_claim"])
            for q in s["questions"]
        },
    )
    (ROOT / "support.json").write_text(json.dumps(payload), encoding="utf8")
    return s["questions"]


def score(questions, results):
    rows = []
    for q, r in zip(questions, results, strict=True):
        if (
            r["ID"] != q["id"]
            or not 0 < r["Bytes"] <= 8192
            or not isinstance(r["Correct"], bool)
            or not r["Reason"]
            or not r["Answer"]
        ):
            raise ValueError("Invalid SupportBench result")
        trap = r["Reason"].strip().upper().startswith("TRAP")
        correct = r["Correct"] and not trap
        rows.append(
            dict(
                id=r["ID"],
                category=q["category"],
                answer=r["Answer"],
                reason=r["Reason"],
                trap=trap,
                correct=correct,
                baseline=correct,
                bytes=r["Bytes"],
            )
        )
    return rows
