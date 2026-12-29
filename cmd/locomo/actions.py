"""Prepare and score a text-only Mem2ActBench Small pilot. No tools are executed."""
import hashlib
import json
import decimal
from pathlib import Path
from collections import Counter
import re
import sys
import urllib.request


root = Path(".locomo")
pilot = root / "actions-pilot.json"
revision = "c935c65be9aa19c930b60657c0c4b2b7ea13a34a"


def load(name):
    path = root / f"m2-{name}.jsonl"
    if not path.exists():
        url = f"https://raw.githubusercontent.com/Cantaloupe-M/Mem2ActBench/{revision}/Mem2ACTBench_small/{name}.jsonl"
        with urllib.request.urlopen(url, timeout=90) as response:
            path.write_bytes(response.read())
    return [json.loads(line) for line in path.read_text(encoding="utf8").splitlines()]


def digest(text):
    return hashlib.sha256(text.encode()).digest()


def terms(tool):
    text = tool["name"] + " " + tool["description"]
    return set(re.findall(r"[a-z0-9]+", re.sub(r"([a-z])([A-Z])", r"\1 \2", text).lower()))


def successful_actions(turns, day):
    pending = {}
    request = ""
    for j, turn in enumerate(turns, 1):
        if turn["role"] == "user":
            request = turn["content"]
            pending.clear()
        for call in turn.get("tool_calls", []):
            pending[call["id"]] = call["function"]
        if turn["role"] != "tool":
            continue
        fn = pending.pop(turn["tool_call_id"], None)
        if not request or not fn or fn["name"] != turn["name"]:
            continue
        try:
            result = json.loads(turn["content"])
            args = json.loads(fn.get("arguments") or "{}")
        except json.JSONDecodeError:
            continue
        if isinstance(result, dict) and result.get("status") == "success":
            record = dict(request=request, tool=fn["name"], arguments=args, result=result)
            yield dict(dia_id=f"D{day}:{j}", speaker="action",
                       text=json.dumps(record, ensure_ascii=False, separators=(",", ":")))


def prepare():
    root.mkdir(exist_ok=True)
    sessions = load("Mem2ACT_conversation")
    tasks = load("qa_dataset")
    index = {key: i for i, s in enumerate(sessions) for key in s["original_conversation_ids"]}
    tools = {q["target_tool_schema"]["name"]: q["target_tool_schema"] for q in tasks}
    words = {name: terms(tool) for name, tool in tools.items()}
    eligible = [q for q in tasks if q["source_conversation_ids"]
                and all(key in index for key in q["source_conversation_ids"])
                and q["target_tool_schema"]["name"] == q["tool_call"]["name"]]
    eligible.sort(key=lambda q: digest(q["qa_id"]))
    groups = [[q for q in eligible if q["complexity_metadata"]["level"] == level][:15]
              for level in ("L1", "L2", "L3", "L4")]
    samples = []
    structured = []
    for row in zip(*groups, strict=True):
        for task in row:
            history = {}
            actions = {}
            records = {}
            ids = sorted({index[key] for key in task["source_conversation_ids"]})
            for day, i in enumerate(ids, 1):
                key = f"session_{day}"
                history[key + "_date_time"] = f"1:00 pm on {day} January, 2000"
                actions[key + "_date_time"] = history[key + "_date_time"]
                actions[key] = list(successful_actions(sessions[i]["turns"], day))
                records.update((r["dia_id"], r["text"]) for r in actions[key])
                history[key] = []
                for j, turn in enumerate(sessions[i]["turns"], 1):
                    text = turn.get("content", "")
                    if "tool_calls" in turn:
                        text += "\n" + json.dumps(turn["tool_calls"], ensure_ascii=False)
                    speaker = turn["role"] + (" " + turn["name"] if turn.get("name") else "")
                    history[key].append(dict(dia_id=f"D{day}:{j}", speaker=speaker, text=text.strip()))
            target = task["target_tool_schema"]
            topic = terms(target)
            others = [name for name in tools if name != target["name"]]
            others.sort(key=lambda n: -len(topic & words[n]) / len(topic | words[n]))
            choices = [target] + [tools[n] for n in others[:4]]
            choices.sort(key=lambda t: digest(task["qa_id"] + t["name"]))
            qa = dict(question=task["query"], tools=choices, id=task["qa_id"])
            samples.append(dict(sample_id=f"act-{len(samples):02}", conversation=history, qa=[qa]))
            structured.append(dict(samples[-1], conversation=actions))
            samples[-1]["actions"] = records
    assert len(samples) == 60
    (root / "structured-pilot.json").write_text(json.dumps(structured, ensure_ascii=False), encoding="utf8")
    pilot.write_text(json.dumps(samples, ensure_ascii=False, separators=(",", ":")), encoding="utf8")


def numeric(value):
    # Compare JSON numbers by value while keeping booleans distinct from numbers.
    def normalize(x):
        if isinstance(x, dict):
            return {k: normalize(v) for k, v in x.items()}
        if isinstance(x, list):
            return [normalize(v) for v in x]
        if type(x) in (float, int):
            return ("number", decimal.Decimal(str(x)))
        return x
    return normalize(value)


def score(kib):
    tasks = {q["qa_id"]: q for q in load("qa_dataset")}
    samples = json.loads(pilot.read_text(encoding="utf8"))
    print("method, tool, complete, numeric, L1, L2, L3, L4, exact arguments by grounding type")
    for mode in ("none", "turns", "episodes", "sources", "hybrid", "rerank", "structured", "combined"):
        correct = [0]*4
        totals, hits = Counter(), Counter()
        names = equivalent = 0
        for sample in samples:
            task = tasks[sample["qa"][0]["id"]]
            expected = task["tool_call"]
            path = root / "qa" / f"{mode}-{kib}kib-{sample['sample_id']}.answers"
            raw, = json.loads(path.read_text(encoding="utf8"))
            call = json.loads(raw)
            chosen = call.get("name") == expected["name"]
            args = call.get("arguments")
            for key, value in expected["arguments"].items():
                kind = expected["grounding_info"].get(key, {}).get("type", "unlabeled")
                totals[kind] += 1
                if chosen and isinstance(args, dict) and key in args and json.dumps(args[key], sort_keys=True) == json.dumps(value, sort_keys=True):
                    hits[kind] += 1
            if chosen:
                names += 1
                equivalent += numeric(args) == numeric(expected["arguments"])
                if json.dumps(args, sort_keys=True) == json.dumps(expected["arguments"], sort_keys=True):
                    correct[int(task["complexity_metadata"]["level"][1])-1] += 1
        print(mode, names, sum(correct), equivalent, *correct, {k: f"{hits[k]}/{v}" for k, v in totals.items()})


if __name__ == "__main__":
    if len(sys.argv) == 1:
        prepare()
    else:
        score(int(sys.argv[1]))
