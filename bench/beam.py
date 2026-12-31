"""Adapt the official JSON conversations. Never load pickle files."""

from datetime import datetime
import json
from dev import split
from dev import BEAM, ROOT, check_beam


def history(folder):
    path = folder / "chat_trunecated.json"
    data = json.loads((path if path.exists() else folder / "chat.json").read_bytes())
    sessions = []
    date = "1970-01-01"  # Sort undated opening turns first. Hide the sentinel at read time.
    position = 0
    for item in data:
        batches = [item] if "turns" in item else next(iter(item.values()))
        for batch in batches:
            session = []
            for turn in batch["turns"]:
                for msg in turn:
                    if msg.get("time_anchor"):
                        date = (
                            datetime.strptime(msg["time_anchor"], "%B-%d-%Y")
                            .date()
                            .isoformat()
                        )
                    text = msg["content"]
                    # Drop the generator's bookkeeping suffix only on an exact metadata match.
                    if msg.get("index"):
                        text = text.removesuffix(" ->-> " + msg["index"])
                    if not text.strip():
                        continue
                    session.append(
                        dict(
                            id=str(position),
                            at=f"{date}T00:00:00.{position:09}Z",
                            speaker=msg["role"],
                            text=text,
                        )
                    )
                    position += 1
            if session:
                sessions.append(session)
    return sessions


def prepare(folder_out=ROOT / "bench"):
    check_beam()
    ids = split(folder_out)["beam"]
    keys = sorted(set(q.rsplit("/", 2)[0] for q in ids))
    if len(keys) != (45 if folder_out.name == "full" else 6) or len(ids) != 20 * len(
        keys
    ):
        raise ValueError("incomplete split")
    references = {}
    for scale in ("1M", "10M"):
        with (folder_out / f"beam{scale}.jsonl").open("w", encoding="utf8") as out:
            for cid in keys:
                if cid.split("/")[0] != scale:
                    continue
                folder = BEAM / cid
                data = json.loads(
                    (folder / "probing_questions/probing_questions.json").read_bytes()
                )
                queries = {}
                for ability, probes in data.items():
                    for i, probe in enumerate(probes):
                        uid = f"{cid}/{ability}/{i}"
                        queries[uid] = probe["question"]
                        references[uid] = probe["rubric"]
                if len(queries) != 20 or not queries.keys() <= set(ids):
                    raise ValueError("not a complete dev conversation")
                messages = history(folder)
                print(cid, len(messages), sum(map(len, messages)))
                print(
                    json.dumps(
                        dict(messages=messages, queries=queries), ensure_ascii=False
                    ),
                    file=out,
                )
    (folder_out / "beam-rubrics.json").write_text(json.dumps(references))


if __name__ == "__main__":
    prepare()
