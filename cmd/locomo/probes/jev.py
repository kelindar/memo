"""Independent Jev classification check. No answers or gold labels are sent."""

from pathlib import Path
import json
import re
import hashlib
import os
import sys
import urllib.request
import urllib.error
from concurrent.futures import ThreadPoolExecutor
from collections import Counter

work = Path(".locomo/assoc")
key = os.getenv("JEV") or re.search(r"(?m)^JEV\s*=\s*(.+)$", Path(".env").read_text())[
    1
].strip().strip("\"'")
src = Path("cmd/locomo/assoc.go").read_text()
kinds = re.findall(r'"([^"]+)"', src.split("var kinds = []string{")[1].split("}")[0])
instructions = re.findall(r'inst\s*:?=\s*"([^"]+)"', src)
assert len(kinds) == 9 and len(instructions) == 2
model = "jev-1.16.0"


def task(pair):
    query, txt = pair
    options = {str(i): s for i, s in enumerate(kinds[: 8 if query else 9])}
    body = json.dumps(
        dict(
            model=model,
            state=txt,
            questions=dict(
                kind=dict(
                    type="choice", instructions=instructions[query], criteria=options
                )
            ),
        ),
        ensure_ascii=False,
    ).encode()
    # At most 512 unique reservations, including failures. No automatic retries.
    assert len(body) + 1024 <= 4200
    path = work / ("jev-" + hashlib.sha256(body).hexdigest() + ".json")
    if not path.exists():
        with path.open("x") as f:
            req = urllib.request.Request(
                "https://api.typesafe.ai/v1/systemone",
                data=body,
                headers={
                    "Authorization": "Bearer " + key,
                    "Content-Type": "application/json",
                },
            )
            with urllib.request.urlopen(req, timeout=30) as res:
                d = json.load(res)
            assert d["model"] == model
            json.dump(
                dict(
                    label=int(d["answers"]["kind"]["choice"]),
                    tokens=d["usage"]["input_tokens"],
                ),
                f,
            )
    d = json.loads(path.read_text())
    assert 0 < d["tokens"] <= 4200
    return d


limit = int(sys.argv[1])
assert 0 < limit <= 256
for q in [False, True]:
    base = json.loads((work / f"labels-{str(q).lower()}.json").read_bytes())
    texts = sorted(base, key=lambda v: hashlib.sha256(v.encode()).digest())[:limit]
    with ThreadPoolExecutor(8) as pool:
        results = list(pool.map(task, [(q, t) for t in texts]))
    print(
        q,
        len(results),
        sum(r["label"] == base[t] for t, r in zip(texts, results)),
        Counter(r["label"] for r in results),
        sum(r["tokens"] for r in results),
    )
