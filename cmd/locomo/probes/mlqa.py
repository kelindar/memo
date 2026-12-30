"""Construct reproducible same-language retrieval stress tests from MLQA dev."""

import hashlib
import json
import zipfile
from pathlib import Path

root = Path(".locomo/lang")
z = zipfile.ZipFile(root / "mlqa.zip")
samples = []
for lang in ("ar", "de", "es", "hi", "vi"):
    data = json.loads(z.read(f"MLQA_V1/dev/dev-context-{lang}-question-{lang}.json"))
    rows = {}
    for article in data["data"]:
        for p in article["paragraphs"]:
            text = p["context"].strip()
            if not 300 <= len(text.encode()) <= 3000:
                continue
            q = p["qas"][0]
            answer = q["answers"][0]["text"]
            if answer and answer in text:
                rows.setdefault(text, (q["id"], q["question"], answer))
    texts = sorted(rows, key=lambda t: hashlib.sha256(rows[t][0].encode()).digest())[
        :64
    ]
    assert len(texts) == 64
    messages = []
    questions = []
    for i, t in enumerate(texts):
        key = f"D1:{i+1}"
        messages.append(dict(text=t, speaker="A", dia_id=key))
        questions.append(
            dict(question=rows[t][1], answer=rows[t][2], category=4, evidence=[key])
        )
    samples.append(
        dict(
            sample_id=lang,
            conversation={
                "session_1": messages,
                "session_1_date_time": "1:00 pm on 1 January, 2020",
            },
            qa=questions,
        )
    )
    print(lang, len(questions), sum(len(t.encode()) for t in texts))
(root / "mlqa.json").write_text(
    json.dumps(samples, ensure_ascii=False), encoding="utf8"
)
