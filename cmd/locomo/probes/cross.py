"""Score the first 64 hybrid candidates on CPU. Cache by exact question and passage list."""
import hashlib
import json
import os
from pathlib import Path
import time

os.environ["TOKENIZERS_PARALLELISM"] = "false"
import numpy as np
import onnxruntime as ort
from tokenizers import Tokenizer

root = Path(".locomo/probes")
tokenizer = Tokenizer.from_file(".locomo/ce/tokenizer.json")
tokenizer.enable_padding()
tokenizer.enable_truncation(max_length=192)
opts = ort.SessionOptions()
opts.intra_op_num_threads = 5
model = ort.InferenceSession(".locomo/ce/model_quint8_avx2.onnx", opts, providers=["CPUExecutionProvider"])
for src in sorted(root.glob("probe-base-conv-*.json")):
    dest = root / src.name.replace("base", "scores")
    cache = json.loads(dest.read_bytes()) if dest.exists() else {}
    out = {}
    for row in json.loads(src.read_bytes()):
        key = str(row["Index"])
        pairs = [(row["Query"], text) for text in row["Pool"]]
        digest = hashlib.sha256(json.dumps(pairs).encode()).hexdigest()
        if cache.get(key, {}).get("hash") == digest:
            out[key] = cache[key]
            continue
        start = time.perf_counter_ns()
        tokens = tokenizer.encode_batch(pairs)
        inputs = {name:np.asarray([getattr(x, attr) for x in tokens], dtype=np.int64)
                  for name, attr in [('input_ids','ids'),('attention_mask','attention_mask'),('token_type_ids','type_ids')]}
        scores = model.run(None, inputs)[0].reshape(-1).tolist()
        assert len(scores)==64
        out[key] = dict(hash=digest, scores=scores, micros=(time.perf_counter_ns()-start)//1000)
    dest.write_text(json.dumps(out))
    print(dest, len(out), flush=True)
