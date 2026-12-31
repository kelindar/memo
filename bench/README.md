# Memo benchmarks

## Smoke test

Run `python bench/run.py` from the repository root. The default is
`smoke`, with a zero budget. Use the [fixture setup](DEV.md#inputs)
and the local SQLite cache described below. A fresh checkout needs the
datasets, the local tokenizer and a populated cache.

| Benchmark | Scored cases | Sampling rule |
|---|---:|---|
| SupportBench | 32 | Eight per category, one query per case |
| PrecisionMemBench | 36 | Up to two per category and all 12 session turns |
| LoCoMo | 200 | Proportional by conversation and category |
| LongMemEval-S | 130 | Proportional by type and abstention status |
| BEAM 1M | 60 | One coding, math and general conversation, 20 questions each |
| BEAM 10M | 60 | Same domains and all ten abilities |

The runner selects by a fixed hash of the source ID. Each sampled history
remains intact. It runs all 89 cheap plain Recall checks and includes the
fixed 36 in the sample comparison. The [reference scores](smoke_baseline.json)
come from the full library replay and the two full BEAM evaluations.
Keep them fixed when testing a change.

The report in `.locomo/bench/smoke/report.json` lists gains and losses by
ID. A lower score on any dataset, either BEAM scale or LoCoMo standard
fails the check. An unchanged sample cannot rule out changes elsewhere.
The runner never starts full judging on a smoke run.

Retrieval reads cached Qwen3 vectors from `.locomo/responses.sqlite`.
Missing vectors stop the run and produce a fixture-specific `*-missing.vec`
file. Keep the database when changing retrieval code. The ranking cache in
`.locomo/bench/ranks.sqlite` invalidates results when retrieval code,
inputs or queries change. Answers and rubric judgments use the response cache.
Only pass `--budget` when funding missing reader or judge prompts. Smoke
never purchases embeddings, even with a positive budget.

## Historical live runs

The full live runner below reproduces the older multi-reading protocol.
`all` runs the five-benchmark smoke test first and stops on a regression.
If no sampled score improves, the subsequent full replay is cache-only.
The historical full comparison covers four datasets. For full BEAM runs,
see [full validation](DEV.md#full-validation).

Run from the repository root with Go, Python 3.11+ and Git. The Python runner uses the standard library except for extracting the SupportBench manuals on the first run. The full live suite also needs Node.js 22.13+ for the upstream TypeScript cross-check. It builds the Go runner, checks full dataset coverage and writes JSON reports to `.locomo/bench/<dataset>-<trial>.json`. Run one harness at a time in a given checkout.

```sh
python bench/run.py all
python bench/run.py all --trial route
python bench/verify_route.py --adaptive --prepare
python bench/run.py all --trial adaptive
python bench/compare.py route adaptive
python bench/run.py precision
python bench/run.py precision-plain --select
python bench/run.py supportbench
python bench/run.py longmemeval --trial selective --trial anchor --trial match
python bench/run.py locomo --trial live --trial check
python -m unittest discover -s bench
go test ./...
```

### Full suite

`python bench/run.py all` builds one binary, runs the live library across four datasets and checks five thresholds using unrounded counts. The command exits nonzero on incomplete coverage, upstream disagreement or a missed target. It writes `.locomo/bench/suite.json` with the fresh reports and pass/fail results. Frozen-only trial runs never qualify. Catalog-assisted Lookup is a separate diagnostic.

| Measurement | Minimum |
|---|---:|
| LongMemEval-S AnswerAt | 450/500 (90%) |
| LoCoMo standard Answer | 1,232/1,540 (80%) |
| LoCoMo overall Answer | 1,609/1,986 (81%) |
| PrecisionMemBench plain Recall | 63/89 (70%) |
| SupportBench | 92/114 (80%) |

`node bench/verify_precision.mjs` rechecks the last named lookup independently. It loads the pinned upstream BaseAdapter and assertion code from Git, substitutes local library IDs for the HTTP search response, and compares the complete ordered pinned, relevant and open-question IDs and grades. This is a local evaluation, not a leaderboard submission.

**Default spend is zero.** Cache misses stop the run. To fund missing calls, explicitly pass e.g. `--budget .05`. The maximum is $0.095 per batch, and a full dataset uses multiple batches. The cap is cumulative across attempts for the same dataset, trial and batch under this harness. Earlier standalone runner charges are separate. Re-run the same command to resume. Completed prompts are read again from cache. Failed calls with uncertain billing retain their reservations. If a paid log is truncated, reconcile the cost before resuming that batch.

The runner reads `OPENAI` for Luna Flex and `OPENROUTER` for Qwen3 embeddings from the environment or a local `.env`. Reader and judge results share the existing SQLite cache in `.locomo/responses.sqlite`, keyed by model and prompt. Use distinct prompt prefixes for different reasoning settings. Embedding batches reuse the original float files. PrecisionMemBench and live complementary searches cache individual vectors in SQLite by model, dimension and exact input, so changing batch order does not trigger new requests. Treat these files as private. Keep the cache and datasets outside Git.

## SupportBench

The [SupportBench scenario](https://github.com/hindsightai/hindsight-datasets/tree/4328f0ffc8ddf895efb3e3262df06adaaf0704d0/supportbench) tests the Nextcloud 32 manuals alongside per-customer chats and approved exceptions. The AMB evaluator and dataset are pinned separately. On a fresh checkout, install the PDF reader into the ignored cache and fetch the data. The fetch command authorizes up to $0.085 per batch of 38 questions. The final command replays all 114 offline.

```sh
python -m pip install --target .locomo/bench/python pymupdf==1.26.7
python bench/run.py supportbench --fetch --budget .085
python bench/run.py supportbench
```

The harness verifies both PDF hashes and caches extracted text by digest. It builds a shared search index over overlapping passages of product documentation using Qwen3 vectors and BM25. Each account has a separate Memo bank for conversations and a complete register of approved changes. At query time Luna reads the account history and proposes two documentation searches. The reader receives the ranked passages, register and a timeline from that first pass. Both readings have an 8,192-byte evidence limit. Only the judge receives the reference and prohibited claim. The harness reads the [upstream judge prompt](https://github.com/hindsightai/agent-memory-benchmark/blob/f98e7c5a78f61a1f63fbfde71189f4d21dfcfbf2/src/memory_bench/dataset/supportbench.py) as a string and requests JSON from Luna. A trap verdict always fails. This is a local text-only evaluation. It omits screenshots and reports the 114 questions, four categories, trap count, peak evidence bytes and incremental costs in `.locomo/bench/supportbench-live.json`.

## Inputs

* **PrecisionMemBench** uses [revision 61a712a](https://github.com/tenurehq/precisionMemBench/tree/61a712a1754e7d27b6dee42da32a2c214b003ece). On a fresh checkout, `python bench/run.py precision --fetch --budget .02` fetches the pinned fixtures and pays for missing embeddings only. Later runs need neither flag. The adapter mirrors the upstream external assertions in Python.
* **LoCoMo** needs [locomo10.json](https://raw.githubusercontent.com/snap-research/locomo/main/data/locomo10.json) at the root. Live evaluation uses all ten histories. Paid runs split the questions into five interleaved batches.
* **LongMemEval-S** needs [the cleaned fixture](https://huggingface.co/datasets/xiaowu0162/longmemeval-cleaned/resolve/main/longmemeval_s_cleaned.json) at `.locomo/lme.json`. Warm the embedding cache using the preparation loop in [BENCHMARKS.md](../BENCHMARKS.md) on a fresh checkout. Live paid runs use 20 batches of 25.

For the routed trial, use `python bench/verify_route.py` to check the frozen search plans and rankings against the current code. This reads the existing retry fixtures, runs the planner at zero budget and rebuilds all three evidence views from the original datasets. It fails if query vectors or packets differ. Use `python bench/run.py all --trial route` for the faster reader and judge replay. See [routed results and limitations](../BENCHMARKS.md#selective-review-using-query-embeddings).

The adaptive trial only needs the original retry inputs and cached corpus and question embeddings. The preparation command builds its evidence with zero budget. Omit `--prepare` to verify those packets against a fresh rebuild. For a cold reader, supply a budget explicitly. Frozen trials support `--jobs 1` through `--jobs 4` for concurrent batches. Each batch enforces its own cap. One job is the default and minimizes duplicate calls when a prompt recurs across batches.

`python bench/compare.py route adaptive` compares the saved QA reports without spending or running models. The first trial is the reference. The comparison checks the complete question ID set and categories, then reports gains and losses separately for each category. Add `--dataset locomo` or `--dataset longmemeval` to compare just one dataset.

## What gets measured

`live` rebuilds the library index from the source conversations and calls Memo's reader. Offline live runs use one complete dataset pass. QA gains and losses compare with the frozen production grades when available. Without those grades, live scores are their own reference. The two QA datasets have different judges. LoCoMo standard excludes category 5. Evidence is limited to 8,192 UTF-8 bytes **per pass**. Multiple passes can read more than that in total.

Other QA trials replay fixed inputs in `.locomo/retry`. They require the historical fixture bundle described in [the retry experiments](../BENCHMARKS.md), including the appropriate alternate packets. They cannot validate a new retrieval implementation. Use `live` for that. `--help` lists available trials. Each replay covers 20 LongMemEval-S or 40 LoCoMo batches. Each report contains question IDs, grades, answers, paired changes, original packet hashes, actual API calls and incremental spend. Reports replace the previous run of the same trial. Offline logs are reused. Paid logs remain for accounting.

PrecisionMemBench has 77 single cases and 12 scored session turns. Its retrieval contract differs from QA. It tests IDs, order and exclusions using the fixture's count limits, with no answer generation. The adapter creates a separate Memo bank for each eligible record set. It supplies the benchmark's pinned facts, open questions, persona, user and scope filters, supersession checks, relation expansion and session mutations. Alias updates rebuild the view before the next query. This simulates update visibility without measuring an in-place write. Only authorized records and queries go to Memo. No expected answer enters ranking.

The scored `lookup` mode calls `Bank.Lookup` with every eligible record’s supplied canonical name and aliases, keyed by message ID. The library filters the full hybrid ranking by consecutive name tokens. The adapter never selects which names to match. There is no typo correction in Lookup. Single-turn and session counts are reported separately.

Four diagnostic controls use the filtered Recall results. `recall` takes the eligible ranking up to the fixture cap. `top1` takes the first hit. `aliases` requires a whole canonical name or supplied alias. `fuzzy` additionally permits a single edit or adjacent transposition for single tokens of at least four characters sharing a two-character prefix. No English word lists are used. The timed section covers warm Memo recall only. Scores on these fixtures do not establish production isolation guarantees.


### Content-only PrecisionMemBench

`python bench/run.py precision-plain` supplies only record content and a neutral speaker label. Message IDs are opaque keys for mapping results. Canonical names, aliases, type labels and explanatory metadata are withheld. The fixture adapter still applies access, lifecycle, pinning and relation rules. Plain Recall selects a leading cluster of strong chunk similarities in hybrid order, subject to the fixture limit. The first-result control uses the same ordering.

`--select` adds two independent Luna judgments on the ranked text, each capped at 8 KiB. It keeps only indices in both selections. This is a benchmark-only experiment that requires generation at query time. It does not change Recall. `python bench/run.py all --select` includes it in the suite and independently verifies all three retrieval reports against the pinned upstream assertions.
