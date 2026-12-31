"""Materialize each source independently so all use the library's common ranking."""

import json
from pathlib import Path

import support

root = Path(".locomo/bench")


def prepare():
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
    with (root / "support.jsonl").open("w", encoding="utf8") as f:
        for source in sources:
            print(json.dumps(source, ensure_ascii=False), file=f)


if __name__ == "__main__":
    prepare()
