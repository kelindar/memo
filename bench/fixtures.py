"""Materialize source messages separately from scoring labels."""

import json
from datetime import datetime
from pathlib import Path
from dev import ROOT, split


def sources(ids):
    for h in json.loads((ROOT / "lme.json").read_bytes()):
        uid = h["question_id"]
        if uid not in ids["longmemeval"]:
            continue
        messages = []
        sessions = h["haystack_session_ids"]
        for i, (date, session) in enumerate(
            zip(h["haystack_dates"], h["haystack_sessions"], strict=True)
        ):
            at = datetime.strptime(date, "%Y/%m/%d (%a) %H:%M")
            messages.append(
                [
                    dict(
                        id=f"{i}-{j}",
                        at=at.strftime("%Y-%m-%dT%H:%M:%S") + f".{j:09}Z",
                        speaker=t["role"],
                        text=t["content"],
                    )
                    for j, t in enumerate(session)
                    if t["content"].strip()
                ]
            )
        yield "longmemeval", messages, {uid: h["question"]}, {
            uid: [str(sessions.index(key)) for key in h["answer_session_ids"]]
        }
    for h in json.loads(Path("locomo10.json").read_bytes()):
        c = h["conversation"]
        messages = []
        while (k := f"session_{len(messages)+1}") in c:
            at = datetime.strptime(c[k + "_date_time"], "%I:%M %p on %d %B, %Y")
            messages.append(
                [
                    dict(
                        id=t["dia_id"],
                        at=at.strftime("%Y-%m-%dT%H:%M:%S") + f".{j:09}Z",
                        speaker=t["speaker"],
                        text=t["text"],
                    )
                    for j, t in enumerate(c[k])
                ]
            )
        questions, gold = {}, {}
        for j, q in enumerate(h["qa"]):
            uid = f"{h['sample_id']}/{j}"
            if uid in ids["locomo"]:
                questions[uid] = q["question"]
                gold[uid] = q["evidence"] if q["category"] != 5 else []
        yield "locomo", messages, questions, gold


def prepare(folder=ROOT / "bench"):
    ids = split(folder)
    labels = {}
    with (folder / "dev.jsonl").open("w", encoding="utf8") as f:
        for dataset, messages, questions, gold in sources(ids):
            print(
                json.dumps(
                    dict(messages=messages, queries=questions), ensure_ascii=False
                ),
                file=f,
            )
            labels.update({k: [dataset, v] for k, v in gold.items()})
    if len(labels) != len(ids["longmemeval"]) + len(ids["locomo"]):
        raise ValueError("incomplete fixtures")
    (folder / "dev-labels.json").write_text(json.dumps(labels))


if __name__ == "__main__":
    prepare()
