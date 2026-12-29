"""Build two deterministic, balanced pilots in the local benchmark cache."""
import collections
import datetime as dt
import json
import locale
import pathlib
import urllib.parse
import urllib.request

locale.setlocale(locale.LC_TIME, "C")
root = pathlib.Path(".locomo")
root.mkdir(exist_ok=True)
repo = "https://huggingface.co/datasets/"
revision = "e3e9b39115b02346824c70d349350de738f8be41"


def load(name, url):
    path = root / name
    if not path.exists():
        with urllib.request.urlopen(url, timeout=90) as response:
            path.write_bytes(response.read())
    return json.loads(path.read_text(encoding="utf-8-sig"))


def sample(name, number, question, answer, sessions, category):
    conversation = {}
    for i, (at, messages) in enumerate(sessions, 1):
        key = f"session_{i}"
        conversation[key + "_date_time"] = at.strftime("%I:%M %p on %d %B, %Y").lower()
        conversation[key] = [
            dict(dia_id=f"D{i}:{j}", speaker=speaker, text=text)
            for j, (speaker, text) in enumerate(messages, 1)
        ]
    return dict(sample_id=f"{name}-{number:03}", conversation=conversation,
                qa=[dict(question=question, answer=answer, category=category)])


def oracle():
    data = load("oracle.json", repo+"xiaowu0162/longmemeval-cleaned/resolve/main/longmemeval_oracle.json")
    counts = collections.Counter()
    kinds = sorted({item["question_type"] for item in data})
    for i, item in enumerate(data):
        kind = item["question_type"]
        if counts[kind] >= 10:
            continue
        counts[kind] += 1
        sessions = []
        for date, turns in zip(item["haystack_dates"], item["haystack_sessions"], strict=True):
            at = dt.datetime.strptime(date, "%Y/%m/%d (%a) %H:%M")
            sessions.append((at, [(t["role"], t["content"]) for t in turns]))
        sessions.sort(key=lambda s: s[0])
        query = "As of " + item["question_date"] + ", " + item["question"]
        yield sample("oracle", i, query, item["answer"], sessions, kinds.index(kind)+10)


def convomem():
    manifest = load("manifest.json", "https://huggingface.co/api/datasets/Salesforce/ConvoMem/revision/"+revision)
    assert manifest["sha"] == revision
    groups = collections.defaultdict(list)
    for file in manifest["siblings"]:
        path = file["rfilename"]
        if path.startswith("core_benchmark/evidence_questions/") and path.endswith(".json"):
            groups[path.split("/")[2]].append(path)
    for k, kind in enumerate(sorted(groups)):
        files = sorted(groups[kind])
        items = []
        for index in (-1, 0):
            url = repo+"Salesforce/ConvoMem/resolve/"+revision+"/"+urllib.parse.quote(files[index])
            data = load(f"{kind}{index}.json", url)
            count = 5 if index == -1 else 10-len(items)
            items.extend(data["evidence_items"][:count])
        for j, item in enumerate(items):
            # ConvoMem gives sequence order only. Assign one synthetic day per session.
            sessions = [(dt.datetime(2000,1,i+1), [(t["speaker"], t["text"]) for t in c["messages"]])
                        for i,c in enumerate(item["conversations"])]
            yield sample("convo", 10*k+j, item["question"], item["answer"], sessions, k+20)


for name, samples in [("oracle", list(oracle())), ("convo", list(convomem()))]:
    assert len(samples) == 60
    (root / (name+"-pilot.json")).write_text(json.dumps(samples), encoding="utf8")
    print(name, len(samples), sum(len(s["conversation"])//2 for s in samples))
