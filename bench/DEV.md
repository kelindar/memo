# Fixed development checks

Run from the repository root. These checks use the same Table-backed ranking
and Qwen3 512-dimensional inputs for each bank. No generator is available to
the ingestion or ranking test. All grading happens after retrieval.

## Original full results

See [the audit](AUDIT.md) for evidence sizes and the current generic reader.
The historical SupportBench score below used additional searches and a
specialized reader. The generic run scored 66/114 and fails the development
check, so new full runs are gated.

| Evaluation | Cases | Result |
|---|---:|---:|
| PrecisionMemBench plain Recall | 89 | 68/89 (76.40%) |
| SupportBench | 114 | 95/114 (83.33%) |
| LoCoMo standard | 1,540 | 1,198/1,540 (77.79%) |
| LongMemEval-S | 500 | 437/500 (87.40%) |
| LoCoMo strict judge | 1,986 | 1,600/1,986 (80.56%) |
| BEAM 1M | 700 | 55.04% mean rubric score |
| BEAM 10M | 200 | 42.57% mean rubric score |
| XQuAD Recall@10 | 120 per language | EN 90%, ZH 94.17%, AR 90%, RU 90.83% |

Plain Recall passed 32 of 43 active cases with 0.779 mean precision. Nine of
twelve sessions returned results, with 0.111 mean drift on those nine.
SupportBench passed 24 of 26 conflicts and 32 of 36 exceptions. LongMemEval-S
session recall was 99.24% and 29 of 30 abstentions were correct.

The harness used hosted Qwen3 Embedding 8B and OpenAI Luna Flex. The common ranking
configuration uses 512 dimensions. SupportBench measures the entire support
workflow including query expansion, the account register and a support reader.
Peak evidence was 7,980 tokens there, 2,796 across LongMemEval-S and LoCoMo,
3,642 on BEAM 1M and 2,802 on BEAM 10M. Undated opening turns in BEAM retain
their original order without a date label. Development and full evaluation
shared caches, including embeddings from previous runs. Recorded incremental
spend for the development and full runs was about $1.96, with a maximum of
$0.0269 per batch. A cold run will cost more.

## Inputs

Follow [the harness setup](README.md) for LoCoMo, LongMemEval-S, PrecisionMemBench
and SupportBench. The two additional sources are
[BEAM](https://github.com/mohammadtavakoli78/BEAM/tree/b2da22eac88bb0874c64665f13457eb99835774a)
and [XQuAD](https://github.com/google-deepmind/xquad/tree/7d30520c717524000f0d9d2f9c10a069acd9d285).
Only the JSON fixtures and the BEAM judge prompt are read. No upstream pickle
files or evaluation scripts are executed. The tokenizer needs its o200k_base
vocabulary cached locally for offline use.

```sh
git clone https://github.com/mohammadtavakoli78/BEAM .locomo/beam-src
git -C .locomo/beam-src checkout --detach b2da22eac88bb0874c64665f13457eb99835774a
git clone https://github.com/google-deepmind/xquad .locomo/xquad
git -C .locomo/xquad checkout --detach 7d30520c717524000f0d9d2f9c10a069acd9d285
python -m pip install --target .locomo/tokenizer tiktoken==0.14.0
python bench/dev.py
python bench/fixtures.py
python bench/beam.py
python bench/xquad.py
python bench/sources.py
```

The manifest uses a fixed SHA-256 ordering and proportional strata for 130
LongMemEval-S questions by type and abstention status, and 200 LoCoMo questions
by conversation and category. Each BEAM scale has three complete conversations
(one each from coding, math and general topics) with 20 questions each.
SupportBench uses all 114 questions. XQuAD uses the same 120 queries across four
languages, each against all 240 paragraphs in that language.

## Retrieval first

```sh
python bench/run.py precision-plain
node bench/verify_precision.mjs plain
```

The first command builds the executable used by the following Python scripts.
Set MEMO_FIXTURE to dev, xquad, beam1M, beam10M or support before running the
Go test. In PowerShell, for example, use the following commands.

```powershell
$env:MEMO_FIXTURE = "dev"
go test -tags bench -run TestDevRetrieval -count=1 -timeout 30m .
python bench/coverage_dev.py
```

The test writes a list of missing inputs and fails on any cache miss. To see
the disjoint batches use `python bench/fill.py dev`. Filling a batch requires
an explicit positive budget, e.g. `python bench/fill.py dev --batch 1 --budget .055`.
Use the same missing-input file across retries. The hash of each batch identifies
its cumulative spending log. Once filled, repeat the retrieval test.
Keep the cache private. It contains original messages and model responses.

The test stores rankings, similarity scores and packet contents by a hash of
the corpus, query and retrieval source files in `.locomo/bench/ranks.sqlite`.
The response database holds per-input embeddings and model outputs by model
and content hash. Cloud embeddings use OpenRouter. Reader, query expansion
and grading use Luna through the OpenAI key.

## Reading and scoring

```sh
python bench/xquad.py score
python bench/packets.py longmemeval
python bench/packets.py locomo
python bench/packets.py beam1M
python bench/beam_score.py beam1M
python bench/packets.py beam10M
python bench/beam_score.py beam10M
python bench/documents.py --prepare
python bench/documents.py
python bench/check_dev.py
```

These commands default to zero spend. A positive `--budget` on the reader or
judge commands authorizes at most that much per batch, including earlier attempts
with the same inputs. No full evaluation should start until the dev check passes.

The single-source reader takes one 8,192-byte packet. The current multi-source
path ranks history and documentation once each using the same original question.
History and documentation
share one evidence packet capped at 8,000 o200k_base tokens including account
records. The reference collection and policy register are supplied by the
application. The answerer sees no expected answers or source annotations.

LongMemEval-S session recall is the mean fraction of distinct required sessions
represented by a packed message ID. XQuAD scores paragraph IDs at rank ten.
PrecisionMemBench active precision counts a missed active case as zero when
nothing is retrieved. Drift averages over nonempty session returns only.

BEAM uses the pinned per-item rubric and equal conversation and ability weights.
Event ordering uses one-to-one semantic matching and normalized Kendall tau-b.
The local evaluator calls hosted OpenAI Luna and requests a boolean JSON match for each event pair.
An undefined ordering receives zero. These are local scores.

## Full validation

Run `python bench/full.py` once the dev checks pass. It writes isolated inputs
under `.locomo/bench/full` for 500 LongMemEval-S, 1,986 LoCoMo, 700 BEAM 1M
and 200 BEAM 10M questions. It reuses the full SupportBench, PrecisionMemBench
and multilingual measurements. The full split includes the development cases.

Set `MEMO_FULL=1` for the Go retrieval test only. Repeat the retrieval steps for
`dev`, `beam1M` and `beam10M`. Add `--full` to `fill.py`, `packets.py`,
`beam_score.py` and `check_dev.py` for this split. The SQLite caches and spending
logs are shared. A changed retrieval trace invalidates the corresponding score.
Replay the reader and judge with zero budget first.
