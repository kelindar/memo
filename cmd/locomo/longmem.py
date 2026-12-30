"""Check the 20 LongMemEval-S result batches against the cleaned source fixture."""

import json
import re
from collections import defaultdict
from pathlib import Path
from statistics import mean, median

import tiktoken

work = Path(".locomo")
enc = tiktoken.get_encoding("o200k_base")


def sessions(question, evidence):
    # Memo emits dates and roles, not session IDs. Only credit unambiguous
    # excerpts matching a single session on that day, ignoring whitespace.
    sources = defaultdict(list)
    for sid, date, turns in zip(
        question["haystack_session_ids"],
        question["haystack_dates"],
        question["haystack_sessions"],
        strict=True,
    ):
        for turn in turns:
            key = date[:10].replace("/", "-"), turn["role"]
            sources[key].append((sid, " ".join(turn["content"].split())))
    found = set()
    day = None
    for entry in re.split(r"(?m)(?=^\[\d{4}-\d\d-\d\d\]$|^(?:user|assistant): )", evidence):
        if not entry:
            continue
        if entry.startswith("["):
            day = entry[1:11]
            continue
        role, _, body = entry.partition(": ")
        text = " ".join(body.split())
        ids = {sid for sid, raw in sources[day, role] if text and text in raw}
        if len(ids) == 1:
            found.update(ids)
    return found


def main():
    questions = json.loads((work / "lme.json").read_bytes())
    results = [
        json.loads(line)
        for i in range(1, 21)
        for line in (work / f"long-{i:02}.jsonl").read_bytes().splitlines()
    ]
    assert len(results) == len({r["question_id"] for r in results}) == 500
    scores = defaultdict(list)
    sizes, tokens, times = [], [], []
    for q, r in zip(questions, results, strict=True):
        assert q["question_id"] == r["question_id"]
        assert r["hypothesis"].strip() and type(r["correct"]) is bool
        packet = r["evidence"]
        size = len(packet.encode())
        assert 0 < size <= 8192
        sizes.append(size)
        tokens.append(len(enc.encode_ordinary(packet)))
        times.append(r["retrieval_us"] / 1000)
        scores["all"].append(r["correct"])
        scores[q["question_type"]].append(r["correct"])
        if "_abs" in q["question_id"]:
            scores["abstention"].append(r["correct"])
        else:
            gold = set(q["answer_session_ids"])
            hits = gold & sessions(q, packet)
            coverage = "all sessions" if hits == gold else "partial" if hits else "none"
            scores[coverage].append(r["correct"])
            marked = [
                turn for session in q["haystack_sessions"]
                for turn in session if turn.get("has_answer")
            ]
            if marked:
                full = all(f"{t['role']}: {t['content']}\n" in packet for t in marked)
                scores["all marked turns in full" if full else "other marked cases"].append(r["correct"])
    for name, values in scores.items():
        print(f"{name:28} {sum(values):3}/{len(values):3} {mean(values):.1%}")
    print(f"Bytes mean {mean(sizes):.1f}, max {max(sizes)}, tokens mean {mean(tokens):.1f}")
    print(f"Cached retrieval median {median(times):.2f} ms, p95 {sorted(times)[474]:.2f} ms")


if __name__ == "__main__":
    main()
