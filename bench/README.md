# Memo benchmarks

## Full results

| Benchmark | Cases | Metric | 8 KiB | 16 KiB | 32 KiB |
|---|---:|---|---:|---:|---:|
| LoCoMo overall | 1,986 | Accuracy | 80.26% | 81.17% | 81.72% |
| LoCoMo standard | 1,540 | Accuracy | 77.60% | 78.77% | 79.48% |
| LongMemEval-S | 500 | Accuracy | 90.60% | 90.40% | 89.00% |
| REALTALK | 728 | Mean judge score | 66.82% | 68.66% | 69.17% |
| BEAM 1M | 700 | Mean rubric score | 56.53% | 59.31% | 60.93% |
| BEAM 10M | 200 | Mean rubric score | 43.74% | 47.86% | 49.47% |

LoCoMo standard excludes adversarial questions. Each budget applies per read.
LongMemEval-S supplies a question date and uses `AnswerAt`. The other rows use
the same reader and judge at every limit.

| Benchmark | Cases | Method | Score |
|---|---:|---|---:|
| [SupportBench](#supportbench) | 114 | Single query, 8,000 tokens | 84.21% |
| PrecisionMemBench | 89 | Plain Recall | 79.78% |
| [XQuAD](AUDIT.md#cross-language-retrieval) | 14,280 | Cross-language Recall@10 | 99.52% |

PrecisionMemBench uses the same 89 cases that informed the similarity
cutoff. Raising the minimum chunk cosine from 0.50 to 0.54 with Qwen3
changed three failures into passes. The result is specific to this
embedding model and has no independent holdout. See the
[cross-language audit](AUDIT.md#cross-language-retrieval) for XQuAD.

## Full evaluations

Run from the repository root with Go, Git and the [local inputs](#inputs).
Only full runs are suitable for reporting. Keep JSON reports under the
ignored `.locomo/bench/` directory. They contain private questions,
answers, evidence, per-case scores and usage.

```sh
go run ./cmd/bench run --full
go run ./cmd/bench run --full realtalk -o .locomo/bench/realtalk.json
go run ./cmd/bench run --full longmemeval --single-pass -o .locomo/bench/control.json
go run ./cmd/bench run --full locomo support -o .locomo/bench/before.json
go run ./cmd/bench run --full locomo support -o .locomo/bench/after.json
go run ./cmd/bench compare .locomo/bench/before.json .locomo/bench/after.json
go run ./cmd/bench failures support --report .locomo/bench/after.json
go run ./cmd/bench cache
```

`beam` selects both scales. Use `beam1M` or `beam10M` for one.
Comparisons require identical suites and IDs. [Cross-language retrieval](AUDIT.md#cross-language-retrieval) runs separately.

## Evidence limits

`--evidence-bytes` sets the maximum UTF-8 bytes per read for LoCoMo,
LongMemEval-S, REALTALK and BEAM. The default is 8192. It includes dates,
speaker names and any draft passed to a review. The query and reader
instructions are outside the limit. SupportBench retains its 8,000-token
protocol and PrecisionMemBench measures plain Recall without a reader.
`--budget` is always a dollar cap.

Use the same frozen reference for each limit. Packet cache keys include
the limit. Identical prompts and embeddings can be reused across limits.
Only the default limit can be frozen as the regression reference.

| Full LoCoMo | 8 KiB | 16 KiB | Gained | Lost |
|---|---:|---:|---:|---:|
| Overall (1,986) | 80.26% | 81.17% | 87 | 69 |
| Standard (1,540) | 77.60% | 78.77% | 75 | 57 |

The same reader and judge scored both limits. The larger packet improved
the net count by 18. The gain is small relative to the number of answers
that changed in both directions.

## REALTALK

[Lee et al.](https://arxiv.org/abs/2502.13270) provide real conversations and
a memory probing task. Memo uses the ten top-level chat files, each in its
own bank, with one stream per session. It indexes cleaned messages with the
supplied speaker, timestamp and optional image caption. No raw images,
reference answers or evidence IDs are sent to retrieval or the reader.

The shared reader answers all 728 probes. The judge uses the
[upstream scoring prompt](https://github.com/danny911kr/REALTALK/blob/48b3ab884a34baf659243d3188df478dd401a70a/eval_memory/qa_tool.py).
The reported score is the question-weighted mean of continuous grades
from 0 to 1, expressed as a percentage. Memo uses Luna for both calls.
This measures retrieval with limited evidence. The original script supplies
the entire conversation. Lexical F1 and persona simulation are excluded.

## Dated conversations

For conversations with explicit question dates and no custom instructions
or rubric, the runner calls `Bank.AnswerAt`. LongMemEval-S supplies those
dates. Each read is limited to 8 KiB, including any draft or prior notes.
The report records the first evidence packet. Use `--single-pass` to replay
the original one-read control with the same questions and judge.
The other suites retain their existing protocols. If a reader returns an
empty answer, the runner retries once with a formatting reminder. It keeps
the original evidence and caches both responses. A second empty answer
fails the run.

| LongMemEval-S reader | Correct | Accuracy |
|---|---:|---:|
| Single pass | 442/500 | 88.40% |
| `AnswerAt` at `dceb46b` | 444/500 | 88.80% |
| `AnswerAt` with dated review | 453/500 | 90.60% |

All three runs used identical first-pass evidence and the same judge.
Dated review gained ten answers and lost one against the previous
`AnswerAt`. These questions informed development. The comparison measures
performance on this dataset, with no independent holdout.

## Caches and spending

Keep `.locomo/responses.sqlite` (512-dimensional Qwen3 vectors, Luna answers and judgments) and `.locomo/bench/ranks.sqlite` (retrieved packets). Packet keys include the retrieval implementation, dependencies, messages, prefix and query. A cold retrieval run can take minutes, especially on BEAM. Dated runs rebuild the bank to exercise the library's retry logic. Both paths reuse cached vectors and model responses.

* Default spend is zero. `run --budget 0.05` permits missing reader and judge requests to OpenAI Luna Flex using `OPENAI`.
* Only add `--fill-embeddings` with a positive budget to buy missing Qwen3 Embedding 8B vectors through `OPENROUTER`. Both keys can come from the environment or local `.env`.
* One invocation shares one cap below $0.10 across all selected suites. Failed requests keep their reservation. A rerun starts a new budget and reuses completed cache entries.
* Paid full runs require an improvement without a regression in the local offline checks. A single newly registered suite absent from the frozen reference can establish its first full result at the default settings. See [developer instructions](../AGENTS.md).

## Inputs

Reuse the existing ignored dataset directories and caches. Git checkouts must be at the listed commits with clean fixture files. The runner reads upstream evaluator prompts as text.

| Local path | Source |
|---|---|
| `.locomo/realtalk` | [REALTALK](https://github.com/danny911kr/REALTALK/tree/48b3ab884a34baf659243d3188df478dd401a70a) |
| `locomo10.json` | [LoCoMo](https://raw.githubusercontent.com/snap-research/locomo/main/data/locomo10.json) |
| `.locomo/lme.json` | [LongMemEval-S cleaned](https://huggingface.co/datasets/xiaowu0162/longmemeval-cleaned/resolve/main/longmemeval_s_cleaned.json) |
| `.locomo/pmb` | [PrecisionMemBench](https://github.com/tenurehq/precisionMemBench/tree/61a712a1754e7d27b6dee42da32a2c214b003ece) |
| `.locomo/beam-src` | [BEAM](https://github.com/mohammadtavakoli78/BEAM/tree/b2da22eac88bb0874c64665f13457eb99835774a) |
| `.locomo/support` | [SupportBench](https://github.com/hindsightai/hindsight-datasets/tree/4328f0ffc8ddf895efb3e3262df06adaaf0704d0) |
| `.locomo/amb` | [SupportBench evaluator](https://github.com/hindsightai/agent-memory-benchmark/tree/f98e7c5a78f61a1f63fbfde71189f4d21dfcfbf2) |

### SupportBench

Copy both `.locomo/bench/<PDF SHA-256>.blocks.json` files with the dataset. These are the original 837 pages of extracted manual text, one JSON string per page. The runner verifies the PDFs and requires these fixtures to preserve exact page boundaries and cache keys. It does not extract PDFs itself.

Each account uses one bank for its chats, exceptions and manuals. The single query has an 8,000-token limit including the requester and date. LoCoMo, LongMemEval-S and BEAM use an 8 KiB packet. BEAM scores rubric items and uses normalized Kendall tau-b for event ordering. PrecisionMemBench uses plain Recall and deterministic pass/fail checks.

When a case supplies its own reader instructions, the runner places them between the evidence and the question. The default conversation prompt keeps its original order. The judge receives the same inputs as before.

On the 114 SupportBench development questions, the two changes interacted. The table compares the same reader text and judge with the implementation at `ebb3d83`.

| Intermediate vectors | Instructions before evidence | Instructions after evidence |
|---|---:|---:|
| Block quantization | 94/114 | 91/114 |
| FP32 | 87/114 | 96/114 |

FP32 with instructions after the evidence gained eight answers and lost six against the original run. The same questions informed development, so the two-answer difference needs independent validation. The stored vector formats are unchanged.

## Adding a suite

Add a loader in `internal/bench` that visits one history at a time, with stable case IDs. Register its name, expected size and sampling rule. Reuse the shared packet reader and implement its grading rule. Keep reference answers out of retrieval and reader prompts. Include a small offline test for the adapter.

## Historical experiments

The [research log](https://github.com/kelindar/memo/blob/dceb46b1afff62ac5907dd414386a088b8f9ec13d818ce2662ab00049c41ca47/BENCHMARKS.md)
and [retired development protocols](https://github.com/kelindar/memo/blob/dceb46b1afff62ac5907dd414386a088b8f9ec13d818ce2662ab00049c41ca47/bench/DEV.md)
are preserved in Git. The [audit](AUDIT.md) documents the performance measurements and judge calibration.
