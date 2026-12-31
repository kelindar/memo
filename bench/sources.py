"""Materialize each source independently so all use the library's common ranking."""

import json
from pathlib import Path

import support

root = Path(".locomo/bench")


def prepare(unified=False):
    support.prepare(False)
    data = json.loads((root / "support.json").read_bytes())
    sources = []
    for account, streams in data["Users"].items():
        queries = {
            q["ID"]: q["Question"] for q in data["Questions"] if q["User"] == account
        }
        for messages in streams.values():
            for i, m in enumerate(messages):
                # Preserve the original order inside a timestamped exchange.
                if not m["At"].endswith("Z"):
                    raise ValueError(m["At"])
                m["At"] = m["At"][:-1] + f".{i:09}Z"
        sources.append(dict(messages=list(streams.values()), queries=queries))
    pages = {}
    for i, doc in enumerate(data["Manuals"]):
        pages.setdefault(doc["Label"], []).append(
            dict(
                id=str(i),
                speaker="document",
                at=f"1970-01-01T00:00:00.{i:09}Z",
                text=doc["Text"],
            )
        )
    sources.append(
        dict(
            messages=list(pages.values()),
            queries={"docs/" + q["ID"]: q["Question"] for q in data["Questions"]},
        )
    )
    name = "support"
    if unified:
        name = "unified"
        raw = json.loads(
            (root.parent / "support/supportbench/supportbench.json").read_bytes()
        )
        shared = sources.pop()["messages"]
        for user, bank in zip(data["Users"], sources, strict=True):
            policies = [
                dict(id=x["id"], at=raw["asked_at"], speaker="policy", text=x["text"])
                for x in raw["exceptions"]
                if x["user"] == user
            ]
            bank["messages"].extend([[item] for item in policies])
            bank["messages"].extend(shared)
            bank["windows"] = [8192, 20480, 24576, 28672, 32768]
    with (root / f"{name}.jsonl").open("w", encoding="utf8") as f:
        for source in sources:
            print(json.dumps(source, ensure_ascii=False), file=f)


if __name__ == "__main__":
    import argparse

    p = argparse.ArgumentParser()
    p.add_argument("--unified", action="store_true")
    prepare(p.parse_args().unified)
