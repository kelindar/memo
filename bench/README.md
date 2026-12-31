# Memo benchmarks

## Smoke test

Run `go run ./cmd/bench` from the repository root with Go, Git and the [local inputs](#inputs). The default run uses only cached model results. It compares each question with [the frozen baseline](smoke_baseline.json) and exits unsuccessfully on a missing input, missing score or lower mean on any split, including LoCoMo standard.

| Suite | Smoke | Full | Stratification |
|---|---:|---:|---|
| SupportBench | 32 | 114 | Eight per category, one query per case |
| PrecisionMemBench | 36 | 89 | Up to two per category and all 12 session turns |
| LoCoMo | 200 | 1,986 | Conversation and category |
| LongMemEval-S | 130 | 500 | Question type and abstention status |
| BEAM 1M | 60 | 700 | Coding, math and general conversations, all ten abilities |
| BEAM 10M | 60 | 200 | Same domains and abilities |

The 518 IDs are fixed. The 154 standard LoCoMo questions are counted within the 200. Each sample keeps its full history. A clean sample can miss a regression elsewhere.

```sh
go run ./cmd/bench
go run ./cmd/bench run beam
go run ./cmd/bench run locomo support -o before.json
go run ./cmd/bench run locomo support -o after.json
go run ./cmd/bench compare before.json after.json
go run ./cmd/bench failures support --report after.json
go run ./cmd/bench run precision --full
go run ./cmd/bench cache
```

`beam` selects both scales. Use `beam1M` or `beam10M` for one. Reports default to `.locomo/bench/go-smoke.json` and `.locomo/bench/go-full.json`. They include per-ID scores, answers, evidence packets (ordered result IDs for PrecisionMemBench), API calls and incremental cost. Use `-o` to keep a snapshot. Compare requires matching suites and IDs. Treat reports as private dataset material.

## Caches and spending

Keep `.locomo/responses.sqlite` (512-dimensional Qwen3 vectors, Luna answers and judgments) and `.locomo/bench/ranks.sqlite` (retrieved packets). The harness reuses the existing SQLite tables. Packet keys include the retrieval implementation, dependencies, messages, prefix and query. The Go migration invalidates old packets once. A cold retrieval run can take minutes, especially on BEAM. Cached vectors survive this rebuild.

* Default spend is zero. `run --budget 0.05` permits missing reader and judge requests to OpenAI Luna Flex using `OPENAI`.
* Only add `--fill-embeddings` with a positive budget to buy missing Qwen3 Embedding 8B vectors through `OPENROUTER`. Both keys can come from the environment or local `.env`.
* One invocation shares one cap below $0.10 across all selected suites. Failed requests keep their reservation. A rerun starts a new budget and reuses completed cache entries.
* Paid full runs require an offline smoke improvement without a regression on the selected suites. Populate missing smoke responses first. An explicit offline `run --full` can replay unchanged results.

## Inputs

Reuse the existing ignored dataset directories and caches. Git checkouts must be at the listed commits with clean fixture files. The runner reads upstream evaluator prompts as text.

| Local path | Source |
|---|---|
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

FP32 with instructions after the evidence gained eight answers and lost six against the original run. The same questions informed development, so the two-answer difference needs independent validation. The stored vector formats and frozen smoke scores are unchanged.

## Adding a suite

Add a loader in `internal/bench` that visits one history at a time, with stable case IDs. Register its name, expected size and frozen sample. Reuse the shared packet reader and implement its grading rule. Keep reference answers out of retrieval and reader prompts. Include a small offline test for the adapter.
