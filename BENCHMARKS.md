# Memory benchmark results

These are historical experiments. For the current five-suite harness and
cache setup, see [Memo benchmarks](bench/README.md). The older commands and
experimental probes are available at Git revision `fbfb403`.

## Content-only PrecisionMemBench

**Current plain Recall scored 68/89 (76.40%)**, including 61/77 single cases and 7/12 session turns. The pinned upstream assertions verified the returned IDs. The library keeps a leading group of strong chunk similarities in hybrid order. A relative gap of 10% and a floor of 0.50 were calibrated on this fixture with Qwen3. Other models may require recalibration. The catalog-assisted Lookup diagnostic scored 83/89.

### Earlier experiments

All 89 cases used only the raw content string and a neutral speaker label. The provider received no catalog names or aliases. Session alias changes are therefore invisible to this trial. The original scoring, scope and relation rules still apply.

| Retrieval | Single | Session | Overall |
|---|---:|---:|---:|
| Recall to the fixture limit | 11/77 | 0/12 | 11/89 (12.36%) |
| Recall first result | 40/77 | 6/12 | 46/89 (51.69%) |
| Recall followed by agreement of two Luna selectors | 64/77 | 8/12 | 72/89 (80.90%) |

The best fixed chunk-similarity cutoff tested scored 61/89. A query-relative cutoff of two standard deviations above the mean scored 62/89. Each selector alone scored 70/89. Keeping their intersection is an in-sample experiment. It requires two model calls after retrieval and does not establish 80% for ordinary Recall. The initial experiments used 156 uncached Luna calls and one new embedding batch ($0.008243 total). The current selector sees a different candidate set after the Recall change.

## SupportBench at 8 KiB

The current [text-only harness](bench/README.md#supportbench) scored **87/114 (76.32%)** with one trap. It gained 55 answers and lost three relative to the first run.

| Category | First run | Current |
|---|---:|---:|
| Manuals only | 16/26 | 23/26 |
| Manuals and customer history | 6/26 | 14/26 |
| Conflicting sources | 9/26 | 20/26 |
| Approved exceptions and paired defaults | 4/36 | 30/36 |

Of the original 79 misses, 44 lacked a cited manual page, 12 contained only excerpts and 23 included at least one complete cited page. A page match alone does not establish that the necessary facts were present. Changing the reader on the original evidence reached 53/114. Adding passage search and a separate approval register reached 82/114. Reading a longer customer history before searching the manuals reached 87/114. A variant with extra raw chat and revised instructions scored 84/114. All use an 8 KiB limit per reading. Multiple readings can consume more in total.

### Original baseline

The first [text-only SupportBench run](bench/README.md#supportbench) used Qwen3 and Luna Flex on all 114 questions with a shared manual bank, 20 isolated customer banks, 260 chats and 35 exception notes. Of the 837 PDF pages, 835 yielded text. The reader saw no gold answers, category labels, source annotations or trap text. The reference evaluator's rubric grades both required facts and incorrect claims.

| Category | Correct | Accuracy |
|---|---:|---:|
| Manuals only | 16/26 | 61.54% |
| Manuals and customer history | 6/26 | 23.08% |
| Conflicting sources | 9/26 | 34.62% |
| Approved exceptions and paired defaults | 4/36 | 11.11% |
| Overall | 35/114 | 30.70% |

Eight answers triggered a trap (7.02%). Peak evidence was 8,192 bytes. Preparation, reading and grading used 137 Qwen3 batches and 228 Luna calls for $0.034656606 total. The cached replay reproduced every answer and judgment. The original run omitted screenshots.

## Library routing at 8 KiB

Both live trials rebuilt the Table from source histories, called the public library and graded the returned answer. Both used the same routing policy. LongMemEval-S supplied a reference date through AnswerAt. Scores are in-sample. The original comparison below explains the calibration.

| Dataset | Previous library | Routed library | Gained / lost |
|---|---:|---:|---:|
| LongMemEval-S | 431/500 | 450/500 (90.00%) | 30 / 11 |
| LoCoMo standard | 1,207/1,540 | 1,233/1,540 (80.06%) | 73 / 47 |
| LoCoMo overall | 1,610/1,986 | 1,610/1,986 (81.07%) | 78 / 78 |

All 2,486 first-pass evidence hashes and grades matched the routed experiment. Four LoCoMo answers differed. The live embedding cache reuses the same vector for a search string that also occurred as a primary question. The historical experiment could use separate native 512-dimensional and truncated Qwen3 vectors for that string. Eight new Luna Flex calls including grading cost $0.00121520, with a maximum of $0.00055290 in any batch. The full cache-only rerun used zero API calls. These are incremental costs.

Run `python bench/run.py longmemeval --trial live` and `python bench/run.py locomo --trial live`. With both routed controls available, `python bench/compare.py route live` compares grades by ID. Each evidence reading is capped at 8,192 UTF-8 bytes. See [answer routing](SPEC.md#answer-routing).

## Adaptive ranking versus full routing

The adaptive trial starts with the library's hybrid ranking. For each speaker, divide their median message size in bytes by the smallest speaker median. Scale each zero-based rank by `1 + (sizeRatio - 1) * (1 - relevance)` and sort ascending. Relevance is the best chunk cosine for the message, scaled from zero at or below the corpus median to one at the peak. A single speaker or a flat upper range leaves the order unchanged. This uses no language rules, role names or generated ingestion data. The structured reader retries once on abstention with the original hybrid evidence. It skips planning, nearby-turn search, scope checks and draft review.

| Dataset | Full routing | Adaptive | Gained / lost |
|---|---:|---:|---:|
| LongMemEval-S | 450/500 (90.00%) | 447/500 (89.40%) | 13 / 16 |
| LoCoMo overall | 1,610/1,986 (81.07%) | 1,611/1,986 (81.12%) | 52 / 51 |
| LoCoMo standard | 1,233/1,540 (80.06%) | 1,212/1,540 (78.70%) | 23 / 44 |
| Multi-hop | 177/282 | 168/282 | 7 / 16 |
| Temporal | 265/321 | 259/321 | 2 / 8 |
| Open-domain | 54/96 | 50/96 | 4 / 8 |
| Single-hop | 737/841 | 735/841 | 10 / 12 |
| Adversarial | 377/446 | 399/446 | 29 / 7 |

On LoCoMo standard, adaptive led 1,203 to 1,195 on the first pass. Its 105 retries added nine net correct answers. Full routing added 38 after the first pass. On LongMemEval-S, adaptive trailed 439 to 442 initially and both gained eight. The final comparison changes both ranking and follow-up policy. The first pass is the cleaner ranking comparison. Both datasets are English.

Each evidence pass fit in 8,192 UTF-8 bytes. Adaptive used 3,038 reader passes versus 3,812 routed, processing about 5.88M versus 7.33M evidence tokens (`o200k_base`, excluding prompts and scope checks). Full routing also used 2,486 precomputed plans and 232 scope checks. With cached Qwen3 embeddings and the same Luna Flex reader and judges, adaptive made 2,236 new Luna calls including grading. Incremental charges were $0.08870 across 20 LongMemEval-S batches and $0.14794 across 40 LoCoMo batches. The maximum was $0.010394 per batch. Full routing replayed at zero cost. A second cache-only adaptive replay reproduced all 2,486 answers and grades.

See the [harness instructions](bench/README.md). Run `python bench/compare.py route adaptive` to compare saved results without replacing the paid reports.

## Selective review using query embeddings

The same experimental policy met all three thresholds in a full, cache-only replay. Ingestion uses the library's existing Table, message vectors and quantized chunks. It needs no generator. All excerpts, labels and any draft in a single pass fit in 8,192 UTF-8 bytes. Multiple passes may process more in total.

The audited replay matched all 2,486 question IDs, questions, reference answers and categories to the source datasets, including all 500 LongMemEval-S question dates. The runner strips IDs, categories, citations and answers before reading, then grades after selecting the final answer. The original plans and evidence were rebuilt from cache. Every final answer and grade matched the previous replay. Routed reports now hash the actual first-pass packet, correcting 442 LongMemEval-S hashes. The shared 0.70 cutoff is calibrated for the current 512-dimensional Qwen3 setup. Revalidate it on independent examples when changing embedding models or query formatting.

| Dataset | Library | Routed | Gained / lost |
|---|---:|---:|---:|
| LongMemEval-S | 431/500 (86.20%) | **450/500 (90.00%)** | 30 / 11 |
| LoCoMo overall | 1,610/1,986 (81.07%) | **1,610/1,986 (81.07%)** | 78 / 78 |
| LoCoMo standard | 1,207/1,540 (78.38%) | **1,233/1,540 (80.06%)** | 73 / 47 |
| Multi-hop | 167/282 | 177/282 | 20 / 10 |
| Temporal | 257/321 | 265/321 | 16 / 8 |
| Open-domain | 49/96 | 54/96 | 10 / 5 |
| Single-hop | 734/841 | 737/841 | 27 / 24 |
| Adversarial | 403/446 | 377/446 | 5 / 31 |

1. Start with the speaker-volume ranking described below and the structured reader.
2. For an abstention, ask the higher-reasoning reader on the original packet. If that also abstains, retry with nearby same-speaker turns. Check scope only when the question mentions a speaker and the proposed reply names an additional speaker. On a failed check retain the first abstention.
3. Otherwise consider two question-only searches. Review the draft against the interleaved ranking only when **both** Qwen3 query vectors have cosine similarity at least 0.70 to the original query and the resulting packet differs from the original.

The first reader abstained on 53 LongMemEval-S and 507 LoCoMo questions. Of these, 45 and 223 reached the nearby-turn retry. The scope check ran on 0 and 232 proposals. The draft review ran on 223 and 275 questions. Query planning was precomputed for every question. The trial reused cached Luna Flex answers, Qwen3 vectors and the original judges. Incremental replay cost was zero. A cold deployment would incur query planning and additional reading costs.

These results are in-sample. We selected the cutoff after inspecting paired outcomes. Replaying decisions with 0.65 gave the same counts, while 0.75 lost one LongMemEval-S answer. The standard gain exactly offset the adversarial loss. The speaker check compares Unicode tokens to speaker labels and does not resolve aliases or inflections. The English QA benchmarks cannot demonstrate multilingual accuracy.

From the repository root, `python bench/verify_route.py` rebuilds search plans, query vectors and packets from the original histories and local caches. Then run `python bench/run.py all --trial route` to score the policy. The verifier needs the original frozen inputs, planned searches and alternate packets described below. It refuses paid calls.

## Cache-first harness and PrecisionMemBench

Run `python bench/run.py all` from the repository root. The [harness guide](bench/README.md) covers fixtures, cache-only runs, budgets and comparison reports.

The [PrecisionMemBench external evaluator](https://github.com/tenurehq/precisionMemBench/tree/61a712a1754e7d27b6dee42da32a2c214b003ece) checks retrieved IDs and exclusions. The adapter enforces fixture scope and user isolation, handles pinned and open records, and applies supplied relation and mutation metadata. Each row below filters the same Memo ranking. The alias experiments use metadata that ordinary conversation messages may lack.

| Policy | Single | Session | Total |
|---|---:|---:|---:|
| Recall to fixture limit | 11/77 | 0/12 | 11/89 |
| **Bank.Lookup with supplied names** | **71/77** | **12/12** | **83/89** |
| First result | 47/77 | 6/12 | 53/89 |
| Adapter control, exact canonical name or alias | 71/77 | 12/12 | 83/89 |
| Adapter control, exact plus one-edit matching | 77/77 | 12/12 | 89/89 |

The suite checks the library Lookup result against 80%. Each view supplies a catalog of canonical names and aliases for all eligible records, independent of the query. The library applies exact token matching in Recall order. All six misses were single-turn cases. The adapter-only exact and fuzzy controls do not count toward the target. With the pinned upstream context builder and assertions, all relevant, pinned and open-question ID lists and grades agreed for all 89 cases.

The live Recall replay had 78 failures from extra IDs and no missing required IDs at the fixture limit. Median warm recall was 508 microseconds. The answer route is never invoked in this retrieval evaluation.

Four Qwen3 batches cost $0.00004547 for 4,547 input tokens. No Luna calls were needed. Median warm recall took 511 µs in one local run, excluding setup, embedding and adapter logic. The upstream assertion blocks matched all 356 local grades. The typo rule was added after examining exact-match misses, so this is an in-sample diagnostic. The result supports a precision filter for explicitly named records. Requiring name matches on ordinary conversations risks missing implicit evidence.

## Speaker volume, split searches and reader checks at 8 KiB

All QA runs used OpenAI Luna Flex with the existing judges and OpenRouter Qwen3 embeddings. Model calls during ingestion were embedding-only. Each retrieval or review packet was capped at 8,192 bytes, including a draft when supplied. Repeated passes increase total context. Experiments used the same evaluation questions during development. No benchmark labels were supplied to retrieval or reading.

| Trial | LongMemEval-S / 500 | LoCoMo / 1,986 | Standard / 1,540 | Incremental USD |
|---|---:|---:|---:|---:|
| Live library | 431 | 1,610 | 1,207 | cached |
| Selective retry | 439 | 1,597 | 1,206 | cached |
| Speaker volume | 443 | unchanged from selective | unchanged from selective | 0.07088 |
| Split retrieval | 439 | coverage only | coverage only | 0.05905 |
| Higher reasoning and revised instructions | 441 | 1,567 | 1,216 | 0.45648 |
| Draft check on split retrieval | 443 | 1,613 | 1,222 | 0.15813 |
| Nearby same-speaker turns on retry | 447 | 1,571 | 1,223 | 0.09225 |
| Stricter attribution on retry | 445 | 1,611 | 1,211 | 0.10496 |
| Two-reader arbitration | 425 | 1,570 | 1,204 | 0.32177 |
| Embedding-routed enumeration | 444 | 1,616 | 1,212 | 0.38897 |
| Scope check on proposed retry | 448 | 1,604 | 1,221 | 0.01660 |
| Cascade on abstention | 449 | 1,574 | 1,229 | cached |

Costs count each new call once, with shared planning and embedding spend of $0.12276 additional. The full QA experiments accounted for $1.791824, including failed request reservations. The largest batch was $0.015095. Exact cache replay matched all 19,888 grades across eight full paired trials. One repeated LoCoMo question had different wording on the higher-reasoning replay without a grade change.

* Speaker volume retains three anchors. For a speaker averaging over 512 bytes among the top 64 hits it multiplies subsequent rank positions by five before packing. All marked turns survived in full on 414/470 answerable LongMemEval-S questions versus 386 for production. LoCoMo packets were byte-identical to the original on all questions.
* Split retrieval uses Luna to propose up to two searches from the question alone. It interleaves three original hits with one per additional search using the same Table and chunk ranking. Splitting alone kept full coverage at 386. With the volume rule on expanded queries it reached 409. LoCoMo complete verbatim coverage fell from 1,213 to 1,204 among 1,533 questions with resolvable citation IDs in this audit. Direct replacement was dropped there. The draft check uses complementary records to review a supported first answer and falls back to evidence preservation on abstention.
* Nearby-turn retries promote turns from the same speaker within six positions of the three leading hits in the same stream. An inference-friendly reader helped standard questions and hurt adversarial ones. The scope check asks whether an alternative addresses the requested person and event. Arbitration of two readings changed too many correct answers. Routing by nearest multilingual question example over-triggered enumeration, including on time questions.
* A cached cascade retained the speaker-volume answer unless it abstained, tried the higher-reasoning answer on original evidence, then used the nearby-turn retry on a second abstention. It reached 449/500 on LongMemEval-S and 1,229/1,540 on LoCoMo standard. It answered only 345/446 adversarial questions correctly, bringing overall LoCoMo to 79.25%. Reproduce with `python bench/run.py all --trial cascade`. No single configuration met all targets.

For existing frozen fixtures use `python bench/run.py all --trial selective --trial anchor --trial match --trial check`. The branches are isolated under `cmd/locomo`. To rebuild extra packets, run `python cmd/locomo/probes/facets.py DATASET --volume --queries` or `--anchor`, then use the overlay commands below with `fusion.json` in place of `preserve.json` for the selected dataset. Repeat the Python command with `--collect`. Split packets require `python cmd/locomo/probes/retry_batches.py facets` first and omit the volume and anchor flags. The legacy batch driver permits paid calls. Use the cache-first harness for regular evaluation.

## Evidence-preserving retrieval versus selective retry

The benchmark reused the same first answers, abstention flags, retry instructions and judge. On abstention, OpenAI GPT-6 Luna Flex selects record numbers from the numbered first packet and supplies search terms in the records' language. The runner keeps those excerpts verbatim, then fills space with unseen turns from the top 128 using existing rank and keyword fusion. Remaining space can reuse other seen turns. It renders dates and speakers chronologically. No extra embeddings or ingestion changes were needed. Qwen3 8B 512d embeddings from OpenRouter were cached.

Each pass has an 8,192-byte evidence limit including headers and record numbers. Numbering can displace lower-ranked turns from the selector. A flagged question now uses three passes (up to 24 KiB total) versus two for selective retry. Routing uses structured fields without English keyword rules. Both benchmarks are English.

| Dataset | Selective retry | Preserve | Gained / lost | Retries | New Luna calls incl. grading | Accounted | Highest batch |
|---|---:|---:|---:|---:|---:|---:|---:|
| LongMemEval-S | 439/500 (87.80%) | 442/500 (88.40%) | 7 / 4 | 61 | 140 | $0.02147 | $0.00258 |
| LoCoMo | 1,597/1,986 (80.41%) | 1,607/1,986 (80.92%) | 25 / 15 | 507 | 1,100 | $0.18116 | $0.01645 |
| LoCoMo standard subset | 1,206/1,540 (78.31%) | 1,216/1,540 (78.96%) | 15 / 5 | 111 | included | included | included |

| Subset | Questions | Selective correct | Preserve correct | Gained / lost |
|---|---:|---:|---:|---:|
| LongMemEval-S multi-session | 133 | 107 | 107 | 0 / 0 |
| Temporal | 133 | 116 | 118 | 3 / 1 |
| User | 70 | 66 | 66 | 2 / 2 |
| Assistant | 56 | 53 | 53 | 1 / 1 |
| Preferences | 30 | 26 | 26 | 0 / 0 |
| Updates | 78 | 71 | 72 | 1 / 0 |
| LoCoMo multi-hop | 282 | 166 | 170 | 4 / 0 |
| Temporal | 321 | 260 | 263 | 3 / 0 |
| Open-domain | 96 | 56 | 51 | 0 / 5 |
| Single-hop | 841 | 724 | 732 | 8 / 0 |
| Adversarial | 446 | 391 | 391 | 10 / 10 |

All 2,486 original packets matched byte for byte. All 1,988 selected excerpts survived repacking. This measures preservation of selected text, not gold evidence recall. The zero-budget replay matched every grade. Duplicate LoCoMo questions conv-48/25 and conv-48/90 shared a retry packet and produced different wording. Replay reused the latter answer for both. The original scores were retained.

Keep this in the runner. Production scored 431/500 and 1,610/1,986. The selector costs an extra call per retry and still trails production on LoCoMo. Even perfect retries would leave 38 and 278 unflagged errors respectively, capping LoCoMo at 86.00%. Of those 278, 102 were multi-hop. First-pass improvements must reach questions where the reader already gave an answer.

To reproduce from the selective retry fixtures and model cache, run in PowerShell with tiktoken available.

```powershell
python cmd/locomo/probes/retry_preserve.py
go build -overlay=.locomo/retry/preserve.json -o .locomo/retry/preserve.exe ./cmd/locomo
$env:ASSOC_CENTERS="redundancy"
.locomo/retry/preserve.exe -mode focused -kib 8 -read -openai -qwen -n 0 -focus-trial assoc-build -trial-batch 0 -budget 0
.locomo/retry/preserve.exe -dataset longmemeval -read -openai -kib 8 -trial-batch 0 -budget 0
python cmd/locomo/probes/retry_preserve.py --collect
go build -o .locomo/retry/variants.exe ./cmd/locomo
python cmd/locomo/probes/retry_batches.py preserve
python cmd/locomo/probes/retry_compare.py --preserve
```

## Selective retry variants at 8 KiB

The controls are the prior structured retry runs (439/500 LongMemEval-S and 1,597/1,986 LoCoMo). Production without a retry scored 431 and 1,610 respectively. All runs used OpenAI Luna Flex for reading and grading and cached Qwen3 embeddings. Each reader pass received at most 8,192 bytes. A retry can process 16 KiB in total. The two English benchmarks exercise language-independent routing, with a separate Korean routing fixture. Multilingual accuracy remains unmeasured.

* **Completeness** changes the first prompt to classify support as complete, partial or unsupported. Only partial triggers a second pass.
* **Complementary evidence** keeps the first three ranked hits, then moves previously selected turns behind unseen ones. It retains the control retry prompt, including the LoCoMo inference instruction. All original packets matched the control byte for byte and all alternate packets changed.
* **Aggregation** changes only the retry prompt to enumerate distinct events, match owners and dates, check operands and calculate totals.
* **Combined** uses all three. The first answer is always replaced when a retry occurs. Reference answers and benchmark categories are used only for evaluation.

“Fixed / broke” compares the final answer with that variant's first pass. “Gained / lost” compares with the prior retry control. Costs include failed request reservations and reflect cache reuse.

| Dataset | Trial | First correct | Retries | Fixed / broke | Final correct | Gained / lost | Calls | Accounted | Peak batch |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|
| LongMemEval-S | Completeness | 425 | 100 | 21 / 10 | 436 (87.20%) | 17 / 20 | 783 | $0.089395 | $0.005899 |
| LongMemEval-S | Complementary evidence | 430 | 61 | 3 / 0 | 433 (86.60%) | 2 / 8 | 73 | $0.009423 | $0.001193 |
| LongMemEval-S | Aggregation | 430 | 61 | 8 / 0 | 438 (87.60%) | 3 / 4 | 83 | $0.099901 | $0.012281 |
| LongMemEval-S | Combined | 425 | 100 | 11 / 24 | 412 (82.40%) | 15 / 42 | 168 | $0.020432 | $0.002836 |
| LoCoMo | Completeness | 1590 | 230 | 25 / 16 | 1599 (80.51%) | 54 / 52 | 3047 | $0.531055 | $0.024065 |
| LoCoMo | Complementary evidence | 1597 | 507 | 24 / 17 | 1604 (80.77%) | 29 / 22 | 568 | $0.160307 | $0.018206 |
| LoCoMo | Aggregation | 1597 | 507 | 10 / 6 | 1601 (80.61%) | 15 / 11 | 556 | $0.344271 | $0.020394 |
| LoCoMo | Combined | 1590 | 230 | 25 / 40 | 1575 (79.31%) | 66 / 88 | 336 | $0.135309 | $0.016441 |

| Correct by category | Questions | Production | Prior retry | Completeness | Complement | Aggregation | Combined |
|---|---:|---:|---:|---:|---:|---:|---:|
| Multi-session | 133 | 103 | 107 | 106 | 107 | 107 | 98 |
| Temporal | 133 | 112 | 116 | 116 | 112 | 115 | 108 |
| User | 70 | 65 | 66 | 65 | 64 | 65 | 64 |
| Assistant | 56 | 54 | 53 | 53 | 52 | 53 | 53 |
| Preferences | 30 | 25 | 26 | 22 | 26 | 26 | 20 |
| Updates | 78 | 72 | 71 | 74 | 72 | 72 | 69 |
| LoCoMo standard | 1540 | 1207 | 1206 | 1193 | 1217 | 1202 | 1164 |
| Multi-hop | 282 | 167 | 166 | 165 | 169 | 166 | 152 |
| Temporal | 321 | 257 | 260 | 256 | 264 | 260 | 244 |
| Open-domain | 96 | 49 | 56 | 48 | 51 | 49 | 47 |
| Single-hop | 841 | 734 | 724 | 724 | 733 | 727 | 721 |
| Adversarial | 446 | 403 | 391 | 406 | 387 | 399 | 411 |

On LongMemEval-S the 100 partial cases had all marked turns in full in 58 first packets and 31 complementary packets. The replacement omitted a previously intact marked turn in 16 of the 24 regressions. Even perfect hindsight selection between the completeness first answer and its two tested retry answers would reach only 449/500. The next experiment should retain the specific supporting turns for the provisional answer and spend remaining bytes on missing evidence.

All 240 batches completed. Rate-limited requests were retried at lower concurrency, with the original reservations retained. The runner accounted for $1.3901 including those reservations. Estimated successful usage was $0.7179. Each of the 9,944 grades matched on zero-budget replay. A duplicate LoCoMo prompt replayed with a differently worded abstention and the same verdict. The original scored runs were kept.

LoCoMo standard accuracy peaked at 1,217/1,540 (79.03%) with complementary evidence. Its ten extra correct standard answers over production came with 16 fewer correct adversarial answers. Even choosing the best final answer among the four new variants with access to the references gives only 1,680/1,986 (84.59%). This diagnostic rules out reaching 90% by switching among these outputs alone.

To reproduce, freeze the structured control inputs described below. Run `python cmd/locomo/probes/retry_complement.py`, then build `./cmd/locomo` with `-overlay=.locomo/retry/complement.json`. Run the overlay at zero budget with the LongMemEval-S batch 0 flags and the LoCoMo assoc-build flags with ASSOC_CENTERS set to redundancy. Run the Python script again with `--collect`. Build the regular runner as `.locomo/retry/variants.exe` and run `python cmd/locomo/probes/retry_batches.py completeness complement aggregate combined`. Resume with the same command. Each batch subtracts previous reservations from its $0.095 limit. Run `python cmd/locomo/probes/retry_compare.py` to verify alignment and compute the paired scores.

## Structured selective retry at 8 KiB

The experimental reader returns an explicit JSON `abstain` boolean. Only that flag triggers a second read. No answer-text comparisons, category labels or reference answers inform routing. The original English benchmark prompts and judges stay in place with the added first-pass field. These are English benchmarks. A Korean fixture tests routing independently of the answer language.

| Dataset | Production | Structured first pass | After retry | Retried | Retry wins / losses | Final wins / losses vs production |
|---|---:|---:|---:|---:|---:|---:|
| LongMemEval-S | 431/500 | 430 | 439 (87.8%) | 61 | 11 / 2 | 20 / 12 |
| LoCoMo | 1,610/1,986 | 1,597 | 1,597 (80.41%) | 507 | 13 / 13 | 54 / 67 |
| LoCoMo standard | 1,207/1,540 | 1,195 | 1,206 (78.31%) | 111 | 12 / 1 | 48 / 49 |
| LoCoMo adversarial | 403/446 | 402 | 391 (87.67%) | 396 | 1 / 12 | 6 / 18 |

The retry uses the existing reader on a packet that defers long messages by 32 ranks. If the packet is identical, the experimental fallback uses the existing inference prompt on that same evidence. Deferral changed 60 of 61 retried LongMemEval-S packets. The unchanged case had no scoring change. No raw LoCoMo message exceeds 512 bytes, so deferral alone makes no changes there. All LoCoMo retries measure the inference fallback. Avoid deploying that fallback globally.

| LongMemEval-S | Control | First | Final | Retried |
|---|---:|---:|---:|---:|
| User | 65 | 64 | 66 | 12 |
| Multi-session | 103 | 105 | 107 | 17 |
| Preferences | 25 | 26 | 26 | 1 |
| Temporal | 112 | 111 | 116 | 22 |
| Updates | 72 | 72 | 71 | 6 |
| Assistant | 54 | 52 | 53 | 3 |

| LoCoMo | Control | First | Final | Retried |
|---|---:|---:|---:|---:|
| Multi-hop | 167 | 165 | 166 | 15 |
| Temporal | 257 | 260 | 260 | 22 |
| Open-domain | 49 | 47 | 56 | 21 |
| Single-hop | 734 | 723 | 724 | 53 |

Each pass is capped at 8,192 bytes, so a retry can process up to 16 KiB in total. The mean evidence tokens per question including retries rose from 1,742 to 1,956 and from 1,972 to 2,476 respectively. The runner used frozen packets from the cached Qwen3 rankings, with no new embedding requests. OpenAI Luna Flex read and judged answers. The 20 LongMemEval-S batches took 782 uncached calls ($0.081646 total, $0.005199 maximum per batch). The 40 LoCoMo batches took 2,952 ($0.352311 total, $0.011251 maximum). These figures include grading and reflect cache reuse. They do not estimate uncached production costs. Two complete zero-budget replays matched the saved scores and answers. An earlier LoCoMo replay failed its comparison before the results stabilized. The exact initial difference was not retained. The dataset contains 12 duplicate question-and-packet occurrences.

LongMemEval-S needs 11 more correct for 90%. Among the 61 remaining errors, 38 never triggered a retry. Of those 38, 21 were multi-session. Forcing the deferred answer for every unflagged question would gain 17 and lose 23. The next experiment should target incomplete lists and missing operands using a structured completeness flag and an alternate packet that prioritizes unseen evidence. On LoCoMo, even perfect correction of every triggered question leaves 278 unflagged errors and caps this gate at 1,708/1,986 (86.0%). Standard questions alone have 236 unflagged errors. Improvements must also reach the first pass.

To reproduce from the saved baseline and alternate packets, run `python cmd/locomo/probes/retry_inputs.py` then build `./cmd/locomo`. Use `-focus-trial structured-retry -dataset longmemeval -openai -read -kib 8 -trial-batch N -budget 0.095` for batches 1–20, and `-dataset locomo` for batches 1–40. Save accounting logs in `.locomo/retry/<dataset>-<N>_0.log`. For retries subtract earlier reservations from the same batch cap. Use zero budget for cache replay and `python cmd/locomo/probes/retry_results.py` for the paired analysis.

## LongMemEval-S follow-up at 8 KiB

Keep the 431/500 production configuration. The experiments used the same 500 questions, Qwen3 embeddings, OpenAI Luna Flex reader and Luna judge. Each packet contained at most 8,192 UTF-8 bytes including dates and speaker labels. Ingestion stayed embedding-only.

| Configuration | Correct | Accuracy | Gains | Losses | Mean evidence tokens | Uncached calls | Cost | Peak batch |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| Adopted control | 431 | 86.2% | — | — | 1,742 | 0 | $0 | $0 |
| Defer long messages | 433 | 86.6% | 25 | 23 | 1,748 | 787 | $0.08101 | $0.00540 |
| Revised reader | 428 | 85.6% | 12 | 15 | 1,742 | 776 | $0.08609 | $0.00564 |
| Both | 433 | 86.6% | 21 | 19 | 1,748 | 755 | $0.08694 | $0.00584 |

| Correct by type | Control | Defer | Reader | Both |
|---|---:|---:|---:|---:|
| Multi-session / 133 | 103 | 105 | 101 | 105 |
| Temporal / 133 | 112 | 115 | 111 | 119 |
| User / 70 | 65 | 65 | 66 | 64 |
| Assistant / 56 | 54 | 54 | 53 | 55 |
| Preference / 30 | 25 | 21 | 23 | 19 |
| Update / 78 | 72 | 73 | 74 | 71 |

Deferral adds 32 to the sort position of messages longer than 512 bytes after the first three hits, preserving ties in original order. The normal packing policy runs on the reordered list. This changed 499 packets. The alternate prompt asks the reader to reconcile evidence, deduplicate events, calculate totals and distinguish incidental uncertainty from missing facts. Combining the two gained seven temporal answers on net but lost six preference answers on net. Neither two-answer lead justifies a production switch.

Retrospectively replacing only the 59 control answers beginning with “Not enough information” with the deferred run's answers yields 439/500 (87.8%). Eight answers improve and none regress. This selection was evaluated on the same data, uses an English prefix and would require a second reader call for 11.8% of questions. Each pass uses its own 8 KiB packet. This is a diagnostic for a possible retry, outside the single-pass comparison.

To reproduce, use the LongMemEval-S overlay procedure below with `long_packing.py --ranks` and a zero-budget batch 0 to export the ranking. Use the production control replay as `.locomo/assoc/adopted-00.jsonl` and the length packets described below. Run `long_shift.py` to check all control packets and freeze the variants. Run `long_score.py` with each of `shift`, `inference` and `joint` and build the corresponding overlay. Score batches 1–20 with a $0.095 cap each and save combined output under `.locomo/assoc/<variant>-<batch>.log`. Use `long_results.py` to check the paired scores. All four sets of 500 answers and grades reproduced from SQLite at zero budget.

### Benchmark response cache

The Go runner shares `.locomo/responses.sqlite` across providers' response keys and concurrent batches. It still reads older loose files on a miss. Embedding vectors, fixtures and scored packets stay separate. For a legacy cache, run `python cmd/locomo/probes/import_cache.py` from the repository root and verify a zero-budget replay. With writers stopped, the optional `--prune` pass removes only matching loose response files after checking SQLite integrity and comparing bytes. Rebuild old binaries before replaying from SQLite.

## Role-independent packing at 8 KiB

Memo now keeps the first three ranked hits eligible for verbatim inclusion. Starting with hit four, text longer than one-sixteenth of the original budget uses its best matching chunk. The existing named-speaker window, chronological rendering and final byte limit still apply. The 512-byte threshold at 8 KiB is a selection rule. A chunk may be longer. No speaker labels are reserved.

| Packing rule after rank three | LongMemEval-S correct | Accuracy | All marked turns in full / 470 | LoCoMo correct |
|---|---:|---:|---:|---:|
| Original packing | 401/500 | 80.2% | 367 | 1,610/1,986 |
| Assistant label | 427/500 | 85.4% | 392 | — |
| Speaker exceeds half the budget across top 16 | 427/500 | 85.4% | 390 | 1,610/1,986 |
| Speaker averages over 512 bytes across top 16 | 427/500 | 85.4% | 388 | 1,610/1,986 |
| **Individual message over 512 bytes** | **431/500** | **86.2%** | 386 | **1,610/1,986** |

The adopted rule gained 45 answers and lost 15 against the original. Against the assistant-specific experiment it gained five and lost one. These are exploratory comparisons on the same questions used to choose the rule. The four-answer advantage over the role-specific version is small. Both speaker aggregates produced the same per-question grades as the role-specific experiment. All three generalizations produced byte-identical LoCoMo evidence to the original on every question. Overall accuracy stayed at 81.07%, including adversarial cases, and standard accuracy at 1,207/1,540 (78.38%).

| LongMemEval-S category | Original | Adopted | Gained | Lost |
|---|---:|---:|---:|---:|
| Multi-session | 87/133 | 103/133 | 21 | 5 |
| Temporal | 99/133 | 112/133 | 18 | 5 |
| User | 65/70 | 65/70 | 0 | 0 |
| Assistant | 55/56 | 54/56 | 0 | 1 |
| Preferences | 22/30 | 25/30 | 5 | 2 |
| Knowledge updates | 73/78 | 72/78 | 1 | 2 |

Mean LongMemEval-S evidence fell from 1,746 to 1,742 tokens, with a peak of 8,192 bytes. The production replay matched all 500 frozen evidence packets, answers and grades, with 13.14 ms median and 21.58 ms p95 cached retrieval. The LoCoMo replay matched all control packets and used the cached reader and judge. The three generalizations together required 258 new direct OpenAI Luna Flex calls costing $0.026276, with a maximum of $0.001606 in any batch of 25. OpenRouter Qwen3 embeddings were fully cached. These are incremental costs, dependent on run order and existing caches.

The control used Memo at commit `3b2208f`. Both benchmarks used the same Luna Flex reader and judge, Qwen3 embeddings, and 8,192-byte evidence limit across variants. The LongMemEval-S scores use a Luna judge and may differ from published evaluations with other judges.

For the general comparisons use the offline packing procedure below with `long_packing.py --general`. Pass `volume`, `length` or `average` as the argument to `long_coverage.py`, `long_score.py` and `long_compare.py`. Use the corresponding variant name in place of `top3` in the overlay and batch log paths. The original control follows.

## LongMemEval-S at 8 KiB

Memo answered **401/500 correctly (80.2%)** on the [cleaned LongMemEval-S dataset](https://huggingface.co/datasets/xiaowu0162/longmemeval-cleaned). Luna Flex read the evidence and graded each answer in a separate request. The judge used [LongMemEval's category-specific criteria](https://github.com/xiaowu0162/LongMemEval/blob/main/src/evaluation/evaluate_qa.py) adapted to JSON. This is a Luna-judged result. Published systems use different readers, judges and context budgets.

| Question type | Memo correct | Memo | [Zep](https://arxiv.org/html/2501.13956v1#S4.SS3) | [Supermemory](https://supermemory.ai/research/runs/longmemeval/) | [Mem0 v3 top 50](https://github.com/mem0ai/memory-benchmarks#results) |
| --- | ---: | ---: | ---: | ---: | ---: |
| Single-session user | 65/70 | 92.9% | 92.9% | 94.3% | 98.6% |
| Single-session assistant | 55/56 | 98.2% | 80.4% | 98.2% | 98.2% |
| Single-session preference | 22/30 | 73.3% | 56.7% | 100.0% | 93.3% |
| Multi-session | 87/133 | 65.4% | 57.9% | 88.7% | 93.2% |
| Temporal reasoning | 99/133 | 74.4% | 62.4% | 95.5% | 94.0% |
| Knowledge update | 73/78 | 93.6% | 83.3% | 94.9% | 93.6% |
| Overall | 401/500 | 80.2% | 71.2% | 94.0% | 94.8% |

The 30 unanswerable questions are included in the categories above. Memo scored 27/30 on them. [Hindsight](https://benchmarks.hindsight.ai/benchmarks) reports 94.6% and its hybrid search baseline scores 74.0%, both using Gemini 3.1 Pro with a Gemini 2.5 Flash-Lite judge. Zep used GPT-4o with about 1,600 context tokens. Supermemory used Claude Sonnet 5.5 with 5,012 tokens on average and reports tuning on 31 questions.

### Method and diagnostics

Each question gets a fresh bank. The harness records user and assistant turns in chronological sessions, skips 12 blank turns, and calls the public `Bank.Answer` with the original question. Only the reader receives the question date. The judge sees the question, reference and answer. Dataset session IDs and answer annotations are excluded from ingestion and retrieval. Identical sentence and query inputs share cached Qwen3 Embedding 8B vectors. The harness requests 512 dimensions directly, the width used by Memo, instead of fetching 4,096 and truncating locally as in the LoCoMo run.

Evidence averaged 8,187.1 bytes and 1,746 tokens (o200k_base). The largest packet was 8,192 bytes, including date and role labels. The cap excludes instructions, question and reply. Median local retrieval took 11.61 ms and p95 took 18.48 ms with cached embeddings under concurrent load. These measurements exclude ingestion, network inference and generation.

Multi-session and temporal questions accounted for 80 of 99 mistakes. Among 470 answerable questions, 422 packets included text matching every labeled session by date, role and unambiguous normalized excerpt. This is an estimate because the packets omit session IDs. A session match can miss the fact itself. For example, on `gpt4_d84a3211` Memo returned the $40 bike lights purchase but missed the $25 chain and $120 helmet prices needed to reach $185.

When every marked answer turn appeared verbatim in full, Memo scored 340/367 (92.6%). It scored 34/103 (33.0%) on the other answerable questions. This diagnostic also reflects question difficulty. A shorter excerpt may still contain the answer.

Estimated API usage was $0.5051. OpenRouter reported $0.4220 for 42,204,399 embedding tokens in 12,136 batches. The harness estimated $0.0830 for 500 Luna Flex answers and 500 Luna Flex judgments using its configured rates. The total includes a $0.000009 embedding format check and is not an invoice.

### Reproduce

Run from the repository root with Go, Python and tiktoken. The harness reads OPENROUTER and OPENAI from the environment or `.env`. Each invocation has a separate USD cap. Cached requests count as zero. The dataset SHA-256 is `d6f21ea9d60a0d56f34a05b609c79c88a451d2ae03597821ea3d5a9678c3a442`.

```powershell
New-Item -ItemType Directory -Force .locomo | Out-Null
curl.exe -fLsS https://huggingface.co/datasets/xiaowu0162/longmemeval-cleaned/resolve/main/longmemeval_s_cleaned.json -o .locomo/lme.json
go build -o .locomo/long.exe ./cmd/locomo
foreach ($i in 1..25) {
    .locomo/long.exe -dataset longmemeval -prepare -kib 8 -trial-batch $i -budget .095
    if ($LASTEXITCODE) { throw "Embedding batch $i failed" }
}
foreach ($i in 1..20) {
    .locomo/long.exe -dataset longmemeval -read -openai -kib 8 -trial-batch $i -budget .05
    if ($LASTEXITCODE) { throw "Answer batch $i failed" }
}
python cmd/locomo/longmem.py
```

The report checks all 500 IDs in order, verifies evidence sizes and summarizes the 20 JSONL files. Use `-read -openai -trial-batch 0 -budget 0` with the same dataset and 8 KiB flags to replay all histories from cache into `.locomo/long-00.jsonl`.

## Vetted synthetic compression and dialogue packing at 8 KiB

Keep the production reader and packer unchanged. On all 1,986 LoCoMo questions the frozen multilingual prototypes improved cited-turn coverage while losing 13 correct answers. The largest accuracy drop was on single-hop questions.

| Method | Overall | Standard | Multi-hop | Temporal | Open | Single | Adversarial | Cited-turn recall | Complete / 1,531 |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Control | 81.07 | 78.38 | 59.22 | 80.06 | 51.04 | 87.28 | 90.36 | 93.05 | 1,360 |
| Decisions compression | 81.37 | 78.57 | 63.12 | 79.44 | 48.96 | 86.80 | 91.03 | 93.32 | 1,361 |
| Frozen synthetic | 80.41 | 77.53 | 58.87 | 80.69 | 51.04 | 85.61 | 90.36 | 93.45 | 1,371 |
| Balanced synthetic | — | — | — | — | — | — | — | 93.37 | 1,366 |

The frozen pair scored 1,597 overall and 1,194 of 1,540 standard. It gained 49 and lost 62 against control (42 and 55 standard), and gained 53 and lost 72 against Decisions. The standard accuracy difference against control had a paired 95% interval of −2.04 to +0.39 percentage points. Mean evidence was 1,973 tokens, peak 8,192 bytes. Median retrieval was 3.0 ms and p95 was 4.54 ms. Ten reader and judge batches used 2,480 direct OpenAI Luna calls and cached Qwen3 embeddings, costing $0.306930 total with a maximum of $0.032428 per batch. Batch zero replay used no calls. Use probe-synthetic with the same reader settings as probe-guarded.

### Diversity audit

The original set had 244 very short filler examples and zero very short useful ones. Length counts letters and digits after Unicode NFKC and case folding. A second generation pass targeted amounts, dates, identifiers, corrections, exceptions, commitments, software errors, personal events and longer social filler. Decisions accepted 686 of 1,194 new examples using the original confidence thresholds. This separate preparation batch cost $0.045643 including 22 Qwen3 batches.

Run assoc-diverse to prepare the second pool and python cmd/locomo/probes/diverse.py to combine both pools. Exclude normalized exact LoCoMo matches, normalized duplicates and vector near duplicates at cosine ≥ 0.97. Within each language and class, select diverse examples by maximizing distance from the closest already selected item, reserving up to half the slots for the second pool. The smallest group sets the quota of 79 per class in each of ten languages. The resulting 1,580 examples include 130 useful replies of at most eight letters or digits, with 8–25 in every language. Script lengths differ and model confidence alone cannot certify labels or multilingual generalization. The two 512d means still occupy 4,096 bytes. Artifacts are under .locomo/assoc in training-v2.csv, diverse-512.json and keep-filler-v2.f32.

Replay with ASSOC_CENTERS=diverse and the coverage overlay. Seven questions gained complete cited-turn coverage and one lost it. Multi-hop complete coverage was 195/279 against 192 control. Only turn IDs are measured here. An excerpt can retain an ID and omit the answer. No reader calls were made for this variant.

### LongMemEval-S offline packing

All 500 control packets matched the saved evidence byte for byte. The table counts questions where **every annotated turn appeared in full** among 470 answerable questions. There were no reader or grading calls. The ranker, stored messages and 8,192-byte limit stayed fixed.

| Packing rule | All / 470 | Multi-session and temporal / 248 | Assistant / 56 |
|---|---:|---:|---:|
| Control | 367 | 155 | 54 |
| Try excerpt when full turn cannot fit | 345 | 140 | 54 |
| Excerpt all assistant messages | 353 | 188 | 6 |
| Both | 353 | 188 | 6 |
| Excerpt assistant messages after rank 1 | 381 | 188 | 34 |
| After rank 3 | 392 | 183 | 49 |
| After rank 5 | 377 | 167 | 53 |
| After rank 8 | 354 | 147 | 53 |

The strongest candidate protects the first three ranked hits and uses the existing excerpt for later assistant turns. It gained 32 complete packets and lost seven overall. Multi-session rose from 72 to 85 and temporal from 83 to 98. Of 78 answerable failures in these categories, 20 gained complete evidence and none lost it. The two abstention failures have no required evidence. Five assistant questions lost full coverage, although all 56 retained the annotated IDs. These exploratory results need paired answer scoring before adoption.

Run python cmd/locomo/probes/long_packing.py, build ./cmd/locomo with -overlay=.locomo/assoc/longpack.json and run with -dataset longmemeval -read -openai -kib 8 -trial-batch 0 -budget 0. Run python cmd/locomo/probes/long_coverage.py to verify and compare packets.


### LongMemEval-S answer scoring at 8 KiB

Keeping the first three ranked hits under the existing packing policy and excerpting later assistant replies raised accuracy by 5.2 percentage points. All other turns followed the original policy. The change applies to the literal assistant role in these histories. This was an exploratory experiment on the same data used to select the cutoff.

| Question type | Questions | Control correct | After rank 3 | Gains | Losses |
|---|---:|---:|---:|---:|---:|
| All | 500 | 401 | 427 | 42 | 16 |
| Multi-session | 133 | 87 | 99 | 18 | 6 |
| Temporal | 133 | 99 | 112 | 18 | 5 |
| Single-session user | 70 | 65 | 65 | 0 | 0 |
| Single-session assistant | 56 | 55 | 54 | 0 | 1 |
| Single-session preference | 30 | 22 | 25 | 5 | 2 |
| Knowledge update | 78 | 73 | 72 | 1 | 2 |

The categories include 30 abstention cases, with 27 correct in both runs. Among 248 answerable multi-session and temporal questions, accuracy rose from 170 to 195 correct. Of the 20 previously missed questions in this subset that gained all marked turns in full, 15 became correct. Across all categories, seven lost complete evidence and two of those answers regressed.

499 packets changed. Mean o200k_base evidence fell from 1,746 to 1,740 tokens with a peak of 8,192 bytes. Frozen packet replay skips retrieval, so its timings do not measure retrieval latency. Both runs replayed at zero budget with identical per-question evidence, answers and grades to their saved results.

The first attempt sent structured responses including notes to the judge for 11 batches. Those grades were discarded. The corrected run used Bank.Answer to extract the answer and reused cached responses. Including both attempts, the runner recorded 1,099 direct OpenAI Luna calls and $0.085357 across 20 batches of 25 questions, at most $0.006040 per batch. Cached Qwen3 embeddings required no new calls.

After the offline packing replay, run long_coverage.py and long_score.py from cmd/locomo/probes using the repository root as working directory. Build ./cmd/locomo with -overlay=.locomo/assoc/top3-overlay.json and use the same LongMemEval flags with batches 1 through 20 and a cap below $0.10 each. Replay batch 0 at zero budget. Run long_compare.py with tiktoken and the batch logs in .locomo/assoc/top3-N_score.log to audit scores and costs.

## Conservative prototype compression at 8 KiB

Both variants retain all 5,882 original messages and keep the existing full-message window, message ranking, Table and speaker handling. They use the same nine cached Qwen3 category prototypes as the unrestricted prototype experiment. No Decisions calls, generated facts, category boosts or graph links enter these two variants.

- **Conservative** trims a sentence only when its cosine with the filler prototype beats every other prototype by at least 0.05. If this would empty an excerpt, the original excerpt is preserved. The cutoff is a margin, not a calibrated probability.
- **Query-aware** adds a third requirement. The sentence must score strictly below the median query cosine of all sentences in the first 64 ranked messages. Ties and higher scores are protected. This rule was fixed before scoring. It uses cached 512-dimensional sentence and query vectors. Production stores pooled Q4 chunks and a VECTOR8 message vector, so deploying this version would require sentence vector access beyond the current Table alone.

### Full English LoCoMo results

| Method | Correct | Overall % | Standard % | Multi-hop % | Temporal % | Open-domain % | Single-hop % | Adversarial % |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Baseline | 1610 | 81.07 | 78.38 | 59.22 | 80.06 | 51.04 | 87.28 | 90.36 |
| Decisions | 1616 | 81.37 | 78.57 | 63.12 | 79.44 | 48.96 | 86.80 | 91.03 |
| Conservative | 1595 | 80.31 | 77.92 | 60.28 | 79.44 | 53.12 | 86.09 | 88.57 |
| Query-aware | 1597 | 80.41 | 77.60 | 59.22 | 80.06 | 47.92 | 86.21 | 90.13 |

The same Luna Flex reader and judge evaluated 1,986 questions including 1,540 standard and 446 adversarial. Every packet fit within 8,192 UTF-8 bytes. A zero-budget replay checked the question index, evidence and category against all stored verdicts. Paired changes below are gains / losses. Confidence intervals are 95% bootstrap ranges for the change in standard accuracy in percentage points, resampling the ten histories together 10,000 times.

| Variant | Reference | Overall | Standard | Multi-hop | Standard change interval |
| --- | --- | --- | --- | --- | --- |
| Conservative | Baseline | 45 / 60 | 40 / 47 | 14 / 11 | -1.49 to 0.68 |
| Query-aware | Baseline | 36 / 49 | 33 / 45 | 10 / 10 | -1.68 to 0.06 |
| Conservative | Decisions | 41 / 62 | 37 / 47 | 7 / 15 | -1.81 to 0.66 |
| Query-aware | Decisions | 46 / 65 | 39 / 54 | 9 / 20 | -1.75 to -0.19 |
| Query-aware | Conservative | 44 / 42 | 31 / 36 | 6 / 9 | -1.44 to 0.56 |

### Evidence retention

| Method | Source recall % | All cited / 1,531 | Multi-hop recall % | All cited / 279 | Mean tokens |
|---|---:|---:|---:|---:|---:|
| Baseline | 93.05 | 1,360 | 85.48 | 192 | 1,971.58 |
| Decisions | 93.32 | 1,361 | 85.79 | 190 | 1,956.30 |
| Conservative | 93.45 | 1,367 | 86.55 | 196 | 1,972.04 |
| Query-aware | 93.40 | 1,367 | 86.15 | 195 | 1,972.11 |

Recall averages the fraction of reference turn IDs in the packet for each standard question with usable annotations. Nine questions lack usable citations. Relative to baseline each safeguard lost an included cited ID on just one question, while Decisions lost one or more on 32. Compared with the baseline, 59 questions under conservative trimming and 41 under query-aware trimming had changed wording inside a retained cited turn, after whitespace normalization. A change can remove either trivial text or necessary detail. On conv-47 question index 40, the query-aware test preserved the frisbee-catching detail that conservative trimming removed.

The two safeguards preserved more cited IDs than the controls. Neither beat either control on overall or standard answer accuracy. The query-aware rule kept the frisbee detail, but the judge still rejected all four answers on that question. The production default remains unchanged.

The two runs used direct OpenAI for 4,881 new Luna calls at an estimated $0.606235 across 20 batches. Conservative used 2,526 calls ($0.313712) and query-aware used 2,355 ($0.292523). The largest batch accounted for $0.032701. Identical prompts reused cached answers and grades. No new embedding charges.

### Reproduction

With the existing Qwen3 cache and control packets, use the association and coverage overlays from the classification experiment. Set `$env:ASSOC_PROTOTYPE_ONLY = '1'` for both offline `assoc-build` runs, then clear it. Use `probe-guarded` and `probe-aware` with the same 8 KiB flags. Keep batches 1 through 10 below $0.10 each, then replay batch 0 at zero budget. Run `python cmd/locomo/probes/association.py` and `python cmd/locomo/probes/association.py coverage`. The older prototype section below describes the initial offline safeguard check before this reader evaluation.

### Embedding-only follow-ups

These additional runs measure retrieval on the same 1,986 questions without generating or judging new answers. Each kept the original full-message window and never removed a whole excerpt. None uses a decision model at query time.

| Method | Source recall % | Complete / 1,531 | Multi-hop recall % | Complete / 279 | Cited turn lost on questions | Changed cited wording on questions |
|---|---:|---:|---:|---:|---:|---:|
| Query plus near-duplicate similarity | 93.05 | 1,360 | 85.48 | 192 | 0 | 2 |
| 16 training examples per class | 93.17 | 1,362 | 85.61 | 193 | 1 | 26 |
| 128 training examples per class | 93.23 | 1,365 | 85.78 | 195 | 1 | 22 |
| 1,000 training examples per class | 93.18 | 1,364 | 85.52 | 194 | 2 | 29 |
| Synthetic multilingual centroids | 93.45 | 1,371 | 86.08 | 198 | 1 | 33 |

The first rule has no category labels. It protects the most query-relevant sentence in the selected chunk. Another sentence is removed only if its cosine with that anchor is at least 0.85 and its relevance falls below the same top-64 median. It changed 448 packets and added 221 turns in total. This rule is language-neutral, although the model, existing query instruction and sentence boundaries still affect multilingual performance.

The next three rows use earlier Decisions labels for supervision. For each held-out conversation, other histories supply distinct sentences after excluding case-insensitive matches in the test history. SHA-256 order determines the sample. Normalize each 512d sentence vector, average separately for filler and useful sentences, then normalize each mean. Trim only when the cosine to filler exceeds the cosine to useful by at least 0.05. No query similarity adjustment is used in these centroid rows.

The independent synthetic experiment generated 100 pairs per language across English, Spanish, French, German, Arabic, Mandarin, Hindi, Japanese, Portuguese and Vietnamese. Each pair consists of generic social padding and a similar utterance containing useful information. Direct OpenAI Decisions evaluated each utterance independently without the proposed class. The filter accepted 825 of 1,000 filler candidates (probability ≥ 0.95) and 997 of 1,000 useful candidates (probability ≤ 0.05). These are model judgments without human certification. After removing exact case-insensitive duplicates and overlaps with the benchmark, the two training sets contained 813 filler and 997 useful sentences. The two frozen means are 4,096 bytes as little-endian float32, useful first, filler second. They are specific to the Qwen3 embedding model and truncation. The multilingual training set alone does not establish multilingual retrieval quality.

Generation and vetting used direct OpenAI Luna and Decisions. Qwen3 was the only model used via OpenRouter (57 batches of embeddings). Estimated total preparation cost was $0.077289, with $0.085183 accounted in the batch including reservations from two incomplete generation attempts. No incomplete set was used. The synthetic pair changed 1,924 packets, adding 5,043 turns in total. Of 1,531 standard questions with usable citations, 11 gained complete coverage and none lost complete coverage. The full reader results appear in the vetted synthetic compression section above.

To reproduce, run the coverage build with `ASSOC_CENTERS=redundancy` to export sentence vectors. Use `python cmd/locomo/probes/centroids.py` with NumPy to fit the held-out centroids. The separate `assoc-vet` trial generates and checks examples in batch 1, or replays at zero budget in batch 0. Run `python cmd/locomo/probes/centroids.py synthetic` to export the fixed pair. For each source in `centroid16`, `centroid128`, `centroid1000` and `synthetic`, set `ASSOC_CENTERS` and run the offline coverage binary with `assoc-build`. Clear the variable before the other experiments.

## Prototype-based excerpt compression at 8 KiB

The full 1,986-question English LoCoMo test keeps the 81.37% Decisions compression rule, replacing its sentence labels with the nearest of nine cached Qwen3 category descriptions by cosine over the first 512 dimensions. Only lower-ranked excerpts are trimmed. The full-message window, Table, Q4 chunks, VECTOR8 vectors, speaker handling, ranker, reader and judge are unchanged. No category boost, query classification, graph or Decisions calls enter this variant. This differs from the earlier prototype ranking experiment.

| Method | Correct | Overall % | Standard % | Multi-hop % | Temporal % | Open-domain % | Single-hop % | Adversarial % | Mean evidence tokens |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Full index | 1,610 | 81.07 | 78.38 | 59.22 | 80.06 | 51.04 | 87.28 | 90.36 | 1,971.58 |
| Decisions trimming | 1,616 | 81.37 | 78.57 | 63.12 | 79.44 | 48.96 | 86.80 | 91.03 | 1,956.30 |
| Prototype trimming | 1,585 | 79.81 | 76.62 | 57.45 | 77.88 | 55.21 | 85.02 | 90.81 | 1,951.98 |

Against the full index, prototype trimming gained 64 answers and lost 89 overall, with 53 gains and 80 losses on standard questions. Against Decisions it gained 47 and lost 78 overall, with 40 gains and 70 losses on standard questions. The paired 95% bootstrap intervals for the standard difference were −2.95 to −0.28 and −3.04 to −0.67 percentage points respectively (10,000 resamples of ten histories).

### Protecting evidence

Prototypes classified 10,488 of 17,111 sentence occurrences as filler (61.3%), versus 8,469 for Decisions (49.5%). An additional offline check required the filler cosine to exceed the next category by at least 0.05 and restored any excerpt that would have disappeared completely. This margin is exploratory. The check covers all 1,986 packets without reader or judge calls.

| Method | Mean source recall % | Complete / 1,531 | Multi-hop recall % | Complete / 279 | Questions losing any previously included cited ID |
|---|---:|---:|---:|---:|---:|
| Full index | 93.05 | 1,360 | 85.48 | 192 | 0 |
| Decisions | 93.32 | 1,361 | 85.79 | 190 | 32 |
| Prototypes | 90.41 | 1,300 | 82.03 | 169 | 116 |
| Prototypes with safeguards, retrieval only | 93.45 | 1,367 | 86.55 | 196 | 1 |

Source IDs alone can hide answer loss. In 59 of the 1,531 questions with usable citations, the guarded method changed the text of at least one retained cited turn compared with the baseline. Some cuts removed only a farewell. In conv-47, question index 40 about pet tricks, it kept the general praise for Max but removed his specific ability to catch frisbees in mid-air. Keep the full index as the production default. A better follow-up would check the relevance of each proposed cut to the query and preserve the whole excerpt on uncertainty.

The runner used direct OpenAI Luna Flex for 2,600 new reader and judge calls, estimated at $0.316014 across ten batches. The largest batch accounted for $0.032870. The nine prototype embeddings and all sentence vectors came from the Qwen3 cache, with no new embedding calls. A zero-budget replay validated the exact evidence and scores, with an 8,192-byte peak and median local retrieval time of 2.64 ms under shared ranking. No production changes.

### Replay

Use the existing Qwen3 cache and no-keyword control from the classification experiment. Rebuild both association binaries as documented below. Set `$env:ASSOC_PROTOTYPE_ONLY = '1'` for both offline `assoc-build` runs and clear it afterward. The scored variant is `probe-protodensity`. Use `-trial-batch 0 -budget 0` for cached replay or batches 1 through 10 under $0.10 each for uncached scoring. Run `python cmd/locomo/probes/association.py` for scores and add `coverage` for source recall. The guarded variant is only reported in coverage.

## Selective embedding with verbatim retention at 8 KiB

The full benchmark used the same 1,986 English LoCoMo questions, direct OpenAI Luna Flex reader and judge, cached Decisions labels and Qwen3 embeddings. Both offline retrieval runs produced identical evidence and source IDs. A zero-budget final replay verified all answers against the saved packets.

| Index | Correct | Overall % | Standard % | Multi-hop % | Temporal % | Open-domain % | Single-hop % | Adversarial % |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| Full | 1610 | 81.07 | 78.38 | 59.22 | 80.06 | 51.04 | 87.28 | 90.36 |
| Pruned | 1576 | 79.36 | 76.75 | 59.93 | 79.44 | 46.88 | 84.78 | 88.34 |
| Selective, verbatim | 1591 | 80.11 | 77.4 | 60.28 | 77.88 | 46.88 | 86.44 | 89.46 |

Keeping the original text recovered 15 correct answers over pruning at the same sentence embedding count. The full index answered 19 more questions correctly than selective embedding. Selective embedding gained three multi-hop answers against the full index but lost seven temporal, four open-domain, seven single-hop and four adversarial answers. Keep full indexing as the default when accuracy is the priority.

Against the full index, selective embedding gained 65 and lost 84 answers overall, gaining 54 and losing 69 on standard questions. Against pruning, selective embedding gained 91 and lost 76 answers overall, gaining 74 and losing 64 on standard questions. The 95% paired bootstrap interval for the standard accuracy difference from the full index was -2.13 to 0.25 percentage points across ten histories.

| Index | Rows | Sentence inputs | Table bytes | Source recall | Complete / 1,531 | Multi-hop recall | Complete / 279 | Mean tokens |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| Full | 5,882 | 17,111 | 8,267,444 | 93.05% | 1,360 | 85.48% | 192 | 1,971.58 |
| Pruned | 4,530 | 8,642 | 5,617,590 | 92.29% | 1,338 | 85.62% | 185 | 1,942.74 |
| Selective, verbatim | 5,882 | 8,642 | 6,075,753 | 92.18% | 1,340 | 83.95% | 181 | 1,947.78 |

The benchmark overlay keeps the original Table schema and verifies all stored text, timestamps, IDs, speakers and sessions against the source. It skips sentences classified as filler when building Q4 chunks and VECTOR8 vectors. Each vector-bearing row stores one count byte followed by one original ordinal per embedded sentence in the chunk blob. This fixture supports at most 255 sentences per turn. Compressed excerpts cover the original span from the first to last matched sentence. The 1,352 turns containing only filler have no vectors. The runner reads these rows into memory for lexical matching and neighboring-turn promotion. Table size excludes that transient list and cached labels.

The initial replay loads the original cached Qwen3 batches for comparison. The input counts measure the sentences actually passed for indexing. Selective embedding cut those inputs by 49.5% and Table bytes by 26.5%. It retrieved fewer cited turns on 60 valid standard questions and more on 41. Source recall counts even partial excerpts. The 8,192-byte maximum includes all headers and labels.

To reproduce with the existing labels and vector cache, run `python cmd/locomo/probes/retain.py` and then `.locomo/assoc/retain.exe -mode focused -kib 8 -read -openai -qwen -n 0 -focus-trial assoc-retain -trial-batch 0 -budget 0`. Run `python cmd/locomo/probes/association.py coverage` for the retrieval report. The answer trial is `probe-retain`. Use batches 1–10 for scoring and batch zero for cached verification. The first attempt hit the OpenAI key spending limit. Resuming used 2,597 successful Luna calls with $0.315029 estimated new usage. The runner accounted for $0.470896 including retained failed-request reservations. The highest cumulative batch was $0.048277. No additional Decisions calls or Qwen3 embeddings were needed for this replay.

## Classification, connections and sentence filtering at 8 KiB

The control is main at `3b2208f`. Its public Context method reproduced every no-keyword packet byte for byte. Each condition covers the same 1,986 English LoCoMo questions, with 1,540 standard and 446 adversarial. Every answer uses at most 8,192 UTF-8 bytes of evidence including headers, the existing Luna Flex reader and the same judge. Repeated questions retain their original indices. No category, evidence ID or reference answer from LoCoMo enters retrieval. These are exploratory comparisons on the same ten conversations.

### Accuracy and paired changes

| Variant | Correct | Overall % | +/− | Std correct | Std % | Std +/− | Std Δ 95% interval |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Control | 1610 | 81.07 | 0/0 | 1207 | 78.38 | 0/0 | 0.0 to 0.0 |
| Type boost | 1605 | 80.82 | 51/56 | 1200 | 77.92 | 41/48 | -1.45 to 0.5 |
| Excerpt trimming | 1616 | 81.37 | 56/50 | 1210 | 78.57 | 47/44 | -0.59 to 0.82 |
| Prototype boost | 1612 | 81.17 | 56/54 | 1212 | 78.7 | 48/43 | -0.61 to 1.39 |
| Semantic links | 1603 | 80.72 | 51/58 | 1197 | 77.73 | 43/53 | -1.67 to 0.27 |
| Context links | 1596 | 80.36 | 44/58 | 1198 | 77.79 | 36/45 | -1.6 to 0.35 |
| Activation | 1588 | 79.96 | 48/70 | 1185 | 76.95 | 41/63 | -2.71 to -0.12 |
| Typed activation | 1592 | 80.16 | 45/63 | 1193 | 77.47 | 36/50 | -2.11 to 0.33 |
| Combined | 1603 | 80.72 | 59/66 | 1203 | 78.12 | 50/54 | -1.22 to 0.97 |
| Prune at ingestion | 1576 | 79.36 | 71/105 | 1182 | 76.75 | 60/85 | -2.8 to -0.61 |

Gains and losses are paired against the control. Intervals are 95% bootstrap ranges for the standard accuracy change in percentage points, resampling ten histories together 10,000 times per comparison. The combined row was selected on this evaluation set and needs independent validation. Small differences can reflect grading or sampling variation.

| Variant | Multi-hop % | Temporal % | Open-domain % | Single-hop % | Adversarial % |
| --- | --- | --- | --- | --- | --- |
| Control | 59.22 | 80.06 | 51.04 | 87.28 | 90.36 |
| Type boost | 60.28 | 78.19 | 48.96 | 87.04 | 90.81 |
| Excerpt trimming | 63.12 | 79.44 | 48.96 | 86.8 | 91.03 |
| Prototype boost | 60.28 | 80.37 | 52.08 | 87.28 | 89.69 |
| Semantic links | 58.16 | 80.69 | 52.08 | 86.09 | 91.03 |
| Context links | 58.87 | 77.88 | 52.08 | 87.04 | 89.24 |
| Activation | 58.16 | 79.75 | 52.08 | 85.02 | 90.36 |
| Typed activation | 58.16 | 78.82 | 51.04 | 86.44 | 89.46 |
| Combined | 63.12 | 78.82 | 50.0 | 86.09 | 89.69 |
| Prune at ingestion | 59.93 | 79.44 | 46.88 | 84.78 | 88.34 |

Excerpt trimming gained six overall and eleven multi-hop answers. The embedding prototype gained five standard answers, the best standard result. Neither standard gain was conclusive. Combining them erased those overall and standard gains. All four connection methods trailed the control on both metrics. Context links led in source recall but lost 14 answers overall. Keep the production ranking and raw text. Excerpt trimming is the most promising candidate for independent multi-hop validation.

### Evidence and expense

| Variant | Recall % | Complete | Multi recall % | Multi complete | Mean tokens | Median ms | New QA calls | New QA cost |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Control | 93.05 | 1360 | 85.48 | 192 | 1971.58 | 3.0 | 0 | $0.0000 |
| Type boost | 93.2 | 1363 | 86.1 | 195 | 1969.71 | 3.0 | 2441 | $0.2992 |
| Excerpt trimming | 93.32 | 1361 | 85.79 | 190 | 1956.3 | 2.66 | 2603 | $0.3172 |
| Prototype boost | 92.93 | 1354 | 85.1 | 189 | 1968.26 | 3.0 | 2576 | $0.3147 |
| Semantic links | 93.28 | 1367 | 85.96 | 197 | 1973.97 | 3.0 | 2595 | $0.3190 |
| Context links | 93.56 | 1370 | 86.03 | 195 | 1971.07 | 3.0 | 2377 | $0.2925 |
| Activation | 93.11 | 1363 | 85.84 | 196 | 1973.96 | 3.0 | 877 | $0.1100 |
| Typed activation | 93.29 | 1367 | 85.75 | 195 | 1973.39 | 3.0 | 2436 | $0.3009 |
| Combined | 92.39 | 1346 | 85.46 | 189 | 1953.49 | 3.0 | 2586 | $0.3156 |
| Prune at ingestion | 92.29 | 1338 | 85.62 | 185 | 1942.74 | 2.01 | 2658 | $0.3169 |

Source recall is the average fraction of referenced message IDs represented in each packet over 1,531 standard questions with usable labels. Complete means all cited IDs appear, including partial excerpts. Nine standard questions had missing or invalid annotations. The multi-hop subset has 279 valid questions. A selected ID does not guarantee that its excerpt contains the answer. A separate instrumented replay verifies the actual packer's output against every scored packet. Median retrieval time uses cached embeddings and labels, shared ranks, concurrent execution and excludes API latency. Token estimates use o200k_base.

Direct OpenAI handled 16,290 Decisions classifications ($0.3854) and 21,149 new Luna reader and judge calls. OpenRouter handled one Qwen3 embedding batch for nine prototypes ($0.00000084). All 114 runner batches together logged $2.9714 in estimated usage and $2.9716 in conservative reservations. The largest cumulative batch was $0.033217. The separate Jev sample used 238,998 input tokens (about $0.0100 at $0.042 per million) with a $0.091 ceiling. Total estimated new spend including Jev was $2.9815. Prices are estimates from usage, not invoices. QA costs depend on cache reuse and run order. In particular, many activation packets reused semantic-link answers. All 14,316 distinct sentence labels and 1,974 distinct question labels were cached. Only type boost uses Decisions for questions.

### What changed

- **Type boost** assigns one of nine labels to each sentence with OpenAI Decisions. The choices are identity, preference, event, intention, relationship, state, general knowledge, decision and conversational filler. A separate Decisions call selects the desired evidence type for the question, excluding filler. A match in the best chunk divides its original message rank plus 20 by 1.55. No text is generated.
- **Excerpt trimming** leaves the normal full-message window intact. It removes filler from the other excerpts and spends any freed space on later evidence. No query classifier.
- **Prototype boost** uses the same rank adjustment. Nine fixed category descriptions are embedded once. The highest cosine with the existing 512-dimensional sentence or question embedding determines the label. The question cannot select filler.
- **Semantic links** use the same Q4 chunks as the library. For each chunk, take its three nearest distinct other messages by best chunk cosine in that history. For the first 12 baseline hits follow the winning chunk's links once. Boost a target using the strongest incoming positive cosine divided by (1 + zero-based seed rank / 8). Reorder using (rank + 20) / (1 + boost), with boost capped at 2. The exact all-pairs build is quadratic and for benchmarking only.
- **Context links** instead consider the two preceding and two following turns in the session, using message cosine divided by turn distance and the same seed decay.
- **Activation** sums incoming semantic votes from different seeds, retaining the cap.
- **Typed activation** multiplies a vote by 0.15 if either chunk starts with filler, 0.75 for matching types, and 1.4 for complementary types. No query classifier.
- **Combined** uses prototype boosting followed by excerpt trimming. The strongest graph method qualifies only with gains on both overall and standard accuracy.
- **Prune at ingestion** drops all sentences classified as filler before Record, skipping empty turns and retaining original speaker, ID and timestamp. It uses the unmodified library ranking and compression. This is an additional comparison requested during the trial.

### Ingestion tradeoff

The full index contains 5,882 messages, 17,111 sentence embedding inputs, 11,012 Q4 chunks and 8,267,444 Table bytes. The separate semantic graph contains 33,036 directed links. Experimental labels and graph edges live outside the Table. Pruning leaves 4,530 messages, 8,642 sentence inputs (49.5% fewer) and 5,617,590 Table bytes (32.1% smaller). Bytes are the sum of mock bucket objects after recording. Input counts describe what would be embedded for a fresh index. Both index builds read cached vectors. Table object sizes can vary slightly across replays. When all sentences in a turn are removed, the turn and any context it supplied disappear from the index.

Pruning lost 34 correct answers overall and 25 standard answers. It removed at least one cited message for 47 questions and all cited messages for 14. On those 47 questions it gained seven correct answers and lost eight. Among the 1,383 valid standard questions with the same number of cited turns in their packets, it gained 37 and lost 69. Identical counts can hide different sources, excerpts and surrounding context. The experiment cannot isolate which of those differences caused each loss. For example, one turn labeled entirely as filler was Jon's reply about the dance festival in conv-30, D1:28, which directly expresses the attitude asked about in the benchmark. Keep the original turns available even when trimming lower-ranked excerpts.

### Separate Jev pilot

Jev 1.16.0 and OpenAI Decisions used the same category descriptions on 256 distinct sentences and 256 distinct questions sampled by SHA-256 order. Jev agreed with OpenAI on 177/256 sentences and 185/256 questions. It classified 56 sentences as filler compared with 89 for OpenAI. This measures agreement without a gold classifier or downstream Jev accuracy. Jev outputs were kept separate from every scored condition. See the [TypeSafe API](https://docs.typesafe.ai/api) and [pricing](https://typesafe.ai/pricing).

### Replay

Prepare the no-keyword baseline and Qwen3 embedding cache in the language section below. The commands here use the populated cache and zero budget. Build from the repository root with Go and use Python 3 with tiktoken. The overlay exposes package-private ranking and packing only to this benchmark.

```powershell
$flags = '-mode focused -kib 8 -read -openai -qwen -n 0 -budget 0 -trial-batch 0'.Split(' ')
go build '-overlay=cmd/locomo/probes/assoc.json' -o .locomo/assoc/bench.exe ./cmd/locomo
python cmd/locomo/probes/coverage.py
.locomo/assoc/bench.exe @flags -focus-trial assoc-label
$env:ASSOC_COMBINE = ''
.locomo/assoc/bench.exe @flags -focus-trial assoc-build
.locomo/assoc/track.exe @flags -focus-trial assoc-build
.locomo/assoc/track.exe @flags -focus-trial assoc-prune
$env:ASSOC_COMBINE = 'prototype density'
.locomo/assoc/bench.exe @flags -focus-trial assoc-build
.locomo/assoc/track.exe @flags -focus-trial assoc-build
$env:ASSOC_COMBINE = ''
foreach ($v in 'type','density','prototype','semantic','adjacency','activation','typed','combined','pruned') {
    .locomo/assoc/bench.exe @flags -focus-trial "probe-$v"
}
python cmd/locomo/probes/association.py
python cmd/locomo/probes/association.py coverage
python cmd/locomo/probes/association.py transitions
```

For fresh data, run assoc-label batches 1–24 before label replay, including the nine prototype embeddings in batch 1. For each probe run batches 1–10 before its batch 0 replay. Use a budget under $0.10 for each paid batch, including reservations for failed attempts. Record the output in `.locomo/assoc/<name>-<batch>.log` using label or the probe name without the prefix. Give retries a unique underscore suffix before the extension. The optional `python cmd/locomo/probes/jev.py 256` uses JEV on the separate 512-label sample, including cached calls.

## Removing English retrieval rules at 8 KiB

All trials keep the Table schema, 512-dimensional Q4 chunks, VECTOR8 messages, speaker matching, BM25, Qwen3 Embedding 8B and the existing Luna Flex reader and judge. No reader retries, Decisions, summaries or generated facts are involved. Inputs to the reader are capped at 8,192 bytes including headers and labels. The changes run only through a benchmark overlay.

- **Current** uses the existing library. All 1,986 original English evidence strings matched the public library replay byte for byte.
- **No keywords** disables temporal and aggregate routing. This removes the English question words, weekday and relative-time lists, and plural suffix checks. It retains the named-speaker balance and normal neighbor promotion.
- **Unicode** uses Unicode sentence boundaries from uniseg v0.4.7 during ingestion and extraction, retaining the original routing.
- **Both** uses Unicode sentence boundaries with no English query routing.
- **Always spread** retains the original splitter and applies the session diversity rule to every query except those naming multiple speakers. It promotes neighbors of eight seeds instead of four.

### LoCoMo

The [original LoCoMo](https://github.com/snap-research/LoCoMo) and the [Chinese translation](https://huggingface.co/datasets/justis-xu/memory-eval-zh) each contain 5,882 turns and 1,986 questions across ten histories. All category and evidence ID lists align. The 1,540 standard questions exclude 446 adversarial questions. Compare paired differences within a language. Translation and grading can affect differences between languages. Both language sets retain their published reference answers.

| Language | Variant | Overall % | +/− | Standard % | Std +/− | Multi % | Temporal % | Open % | Single % | Adv % | Tokens | Median ms |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| en | Current | 80.92 | 0/0 | 78.12 | 0/0 | 60.28 | 80.37 | 52.08 | 86.21 | 90.58 | 1978.22 | 7.09 |
| en | No keywords | 81.07 | 33/30 | 78.38 | 31/27 | 59.22 | 80.06 | 51.04 | 87.28 | 90.36 | 1971.58 | 7.01 |
| en | Unicode | 80.72 | 11/15 | 77.92 | 10/13 | 58.16 | 81.0 | 55.21 | 85.97 | 90.36 | 1978.12 | 7.63 |
| en | Both | 80.87 | 40/41 | 78.18 | 37/36 | 58.51 | 79.44 | 54.17 | 87.04 | 90.13 | 1971.54 | 7.54 |
| en | Always spread | 79.56 | 27/54 | 76.3 | 18/46 | 57.8 | 78.82 | 55.21 | 83.95 | 90.81 | 1989.9 | 7.18 |
| zh | Current | 77.24 | 0/0 | 74.29 | 0/0 | 57.45 | 72.9 | 48.96 | 83.35 | 87.44 | 2361.85 | 5.01 |
| zh | No keywords | 77.24 | 0/0 | 74.29 | 0/0 | 57.45 | 72.9 | 48.96 | 83.35 | 87.44 | 2361.85 | 5.05 |
| zh | Unicode | 77.04 | 98/102 | 74.42 | 94/92 | 54.61 | 74.14 | 48.96 | 84.07 | 86.1 | 2400.35 | 4.14 |
| zh | Both | 77.04 | 98/102 | 74.42 | 94/92 | 54.61 | 74.14 | 48.96 | 84.07 | 86.1 | 2400.35 | 4.07 |
| zh | Always spread | 75.68 | 67/98 | 72.08 | 53/87 | 51.42 | 72.59 | 46.88 | 81.69 | 88.12 | 2371.29 | 5.2 |

Overall and standard gains and losses are paired against the same language's current control. Multi-hop, temporal, open-domain, single-hop and adversarial denominators are 282, 321, 96, 841 and 446. Evidence tokens use tiktoken o200k_base. Local retrieval timings are indicative and include shared Table ranking, routing and packing with cached vectors under concurrent load. They exclude inference, network calls and ingestion.

Removing English query routing is the simplest candidate. It changed 784 English packets and improved standard accuracy by four answers out of 1,540. Single-hop gained nine answers while multi-hop lost three, temporal lost one and open-domain lost one. The paired 95% bootstrap interval for the standard difference is −1.01 to +1.55 percentage points (10,000 resamples of ten histories). This is weak evidence for an accuracy gain. Chinese packets were unchanged. Unicode splitting changed all Chinese packets, gaining 98 and losing 102 answers overall. Neither Unicode splitting nor unconditional session diversity consistently helped dialogue.

### Multilingual passage check

For [MLQA](https://github.com/facebookresearch/MLQA) the runner selects 64 distinct same-language development passages per language with 300–3,000 UTF-8 bytes, sorted by a hash of the first question ID. It uses each passage as a message with a common speaker and date, asks the first question about it and grades against the first reference with the same Luna judge. Each language has its own retrieval pool. These results describe this 320-question retrieval check and are separate from official extractive QA scores and conversational LoCoMo.

| Language | Current | No keywords | Unicode | Both | Always spread |
| --- | --- | --- | --- | --- | --- |
| Arabic | 46/64 | 46/64 | 43/64 | 43/64 | 49/64 |
| German | 44/64 | 44/64 | 41/64 | 41/64 | 48/64 |
| Spanish | 47/64 | 47/64 | 47/64 | 47/64 | 54/64 |
| Hindi | 50/64 | 50/64 | 50/64 | 50/64 | 51/64 |
| Vietnamese | 46/64 | 46/64 | 47/64 | 47/64 | 54/64 |
| Pooled | 233/320 | 233/320 | 228/320 | 228/320 | 256/320 |

No English routing rule changed a packet on these five samples. The Unicode splitter changed 247 of 320. Always spread has only one session to choose from here. Its gain comes from changing neighbor promotion on independent passages. It does not establish a benefit for dialogue. English model instructions and the Unicode letter/number tokenizer remain unchanged throughout. In particular, that tokenizer does not implement dictionary word segmentation for unspaced scripts.

### Verification and reproduction

The first experimental implementation accidentally reversed the named-speaker order for some English questions. The corrected overlay calls the same routing code as the control for multi-speaker queries. A regression test checks that ordering, plus sentence boundaries in Chinese and Hindi. All final comparisons use the corrected evidence. The budget counts the superseded attempts too. Final scores use a zero-budget replay from the shared cache so that identical packets and questions reuse the same answer and grade.

Across 146 batches the largest cumulative reservation was $0.071156 including retries. The runner logged 16,022 direct OpenAI Luna calls ($1.837394) and 865 OpenRouter Qwen3 embedding batches ($0.006952). Estimated new usage was $1.844346, with $2.337255 conservatively accounted including failed requests. Cached work is excluded from new usage. These figures are runner estimates, not an invoice.

Download the [Chinese JSON](https://huggingface.co/datasets/justis-xu/memory-eval-zh/resolve/e209267490c686980b29c1bd9571a01edcde1877/locomo/locomo10_zh.json) to `.locomo/lang/zh.json` and the [MLQA archive](https://dl.fbaipublicfiles.com/MLQA/MLQA_V1.zip) to `.locomo/lang/mlqa.zip`. Prepare the original English library replay first. From the repository root, use PowerShell with Python, tiktoken and Go installed.

```powershell
python cmd/locomo/probes/mlqa.py
python cmd/locomo/probes/language.py
$flags = '-mode focused -kib 8 -read -openai -qwen -n 0 -budget 0 -trial-batch 0'.Split(' ')
foreach ($lang in 'en','zh','mlqa') {
    foreach ($u in '0','1') {
        $env:LANG_UAX = $u
        .locomo/lang/language.exe @flags -language $lang -focus-trial lang-build
    }
    foreach ($variant in 'langbase','neutral','uax','simple','spread') {
        if ($lang -eq 'en' -and $variant -eq 'langbase') { continue }
        .locomo/lang/language.exe @flags -language $lang -focus-trial "probe-$variant"
    }
}
python cmd/locomo/probes/languages_report.py
```

This example is offline. Fresh runs use batch 1 for each embedding preparation, then batches 1–10 per scoring condition, each with a positive cap below $0.10. Record each run under `.locomo/lang/` as `setup-<lang>-<u>.log` or `<lang>-<variant>-<batch>.log`. Deduct earlier reservations when retrying, append a unique `-rN` before the extension, and run batch 0 for the final report. Identical evidence can replay directly from the other condition's cache.

## Decisions after abstention and local calendar dates

All 1,986 questions use the original references, Luna judge and an 8,192-byte evidence cap. The three Decisions variants use the same frozen baseline evidence, original answers and revised reader responses. The runner applies one Luna predicate after each of the 502 explicit abstentions. It retries at probability 0.5 or above and preserves the original answer on refusal. No category, grade, reference or retry answer is supplied to Decisions. The notes come from the first reader response. The question-only variant has no evidence to evaluate support.

| Variant | Overall | Standard | Multi-hop | Temporal | Open-domain | Single-hop | Adversarial | Retries | Refusals | Gains / losses vs selective | New calls | USD |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Library | 80.92% | 78.12% | 60.28% | 80.37% | 52.08% | 86.21% | 90.58% | 0 | — | 0 / 3 | 0 | 0 |
| Selective retry | 81.07% | 78.31% | 60.28% | 80.37% | 55.21% | 86.21% | 90.58% | 9 | — | — | 0 | 0 |
| Question | 80.92% | 78.12% | 60.28% | 80.37% | 52.08% | 86.21% | 90.58% | 1 | 224 | 0 / 3 | 501 | 0.0065265 |
| Question + notes | 81.07% | 78.38% | 60.28% | 81.00% | 53.12% | 86.33% | 90.36% | 49 | 14 | 4 / 4 | 501 | 0.0131564 |
| Question + evidence | 80.77% | 78.31% | 60.28% | 81.31% | 52.08% | 86.21% | 89.24% | 155 | 36 | 3 / 9 | 501 | 0.1096629 |

All 1,506 votes were verified against cached predicate results and the selected answers and grades. One duplicate input per variant was served from cache. The notes variant traded one adversarial answer for one standard answer on net compared with selective retry. It required 40 extra reader retries and 501 new Decisions calls. Keep selective retry as the simpler experimental option. Total Decisions spend was $0.1293458 across 30 batches and the largest batch was $0.0124811. All requests used OpenAI directly. No new embeddings were required.

### Calendar follow-up

The separate calendar trial changed 311 evidence packets and achieved 1,601/1,986 (80.61%), 1,197/1,540 standard (77.73%) and 252/321 temporal (78.50%). It gained 10 and lost 16 against the library. It averaged 1,987 evidence tokens with 5.00 ms median retrieval and cost $0.04995636 for 420 uncached reader and judge calls over ten batches. Peak batch cost was $0.0057811.

The runner matches compound phrases first, preserves the source wording, annotates only questions that ask for time or duration, and uses source locations before packing. It interprets calendar weeks as Monday through Sunday and keeps month and year precision. This choice can conflict with references that describe a rolling week. For example, conv-41 index 4 expects the week before January 1, 2023 and the judge rejected December 19–25. The dataset has no offsets. An additional test covers UTC+4 near midnight. The production table retains UTC instants and cannot reconstruct the original time zone on its own.

A verified annotation mismatch occurs at conv-26, question index 5. In D2:1, on Thursday May 25, 2023, Melanie says she ran the charity race “last Saturday”. May 20 is correct. The reference specifies the previous Sunday (May 21). The original judge marked May 20 wrong. No score above was adjusted.

For replay, use the probe commands below with `probe-gate-question`, `probe-gate-notes`, `probe-gate-evidence` and `probe-calendar` in batches 1–10. Set `PROBES=calendar` during offline preparation for the calendar packets. The gates require cached baseline and revised reader responses and grades. Run `python cmd/locomo/probes/report.py select gate-question gate-notes gate-evidence calendar` to audit the traces and per-batch costs.

## Standard accuracy probes at 8 KiB

The frozen control is the public 512d Q4 library with 1,986 questions across ten histories. Standard accuracy excludes 446 adversarial questions. The standard target of 90% requires 1,386 correct answers out of 1,540. All variants use the same Table, cached Qwen3 Embedding 8B inputs, 8,192-byte evidence ceiling and Luna Flex judge. No generation ran during ingestion. Reader calls use OpenAI directly. No production code changed.

### Accuracy

| Variant | Overall | Standard | Multi-hop | Temporal | Open-domain | Single-hop | Adversarial | All +/− | Standard +/− |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Luna baseline | 80.92 | 78.12 | 60.28 | 80.37 | 52.08 | 86.21 | 90.58 | 0/0 | 0/0 |
| Luna pilot | 81.19 | 79.87 | 57.14 | 72.22 | 69.23 | 92.68 | 86.05 | 0/0 | 0/0 |
| Terra pilot | 81.68 | 78.62 | 60.71 | 66.67 | 76.92 | 90.24 | 93.02 | 9/8 | 6/8 |
| Revised prompt | 80.01 | 77.6 | 59.57 | 79.13 | 55.21 | 85.61 | 88.34 | 45/63 | 40/48 |
| Route inference | 80.97 | 78.18 | 60.28 | 80.37 | 53.12 | 86.21 | 90.58 | 4/3 | 4/3 |
| Retry abstentions | 80.92 | 78.83 | 60.28 | 81.31 | 59.38 | 86.33 | 88.12 | 11/11 | 11/0 |
| Route ∩ retry | 81.07 | 78.31 | 60.28 | 80.37 | 55.21 | 86.21 | 90.58 | 3/0 | 3/0 |
| Route ∪ retry | 80.82 | 78.7 | 60.28 | 81.31 | 57.29 | 86.33 | 88.12 | 12/14 | 12/3 |
| MiniLM | 80.01 | 77.08 | 56.38 | 80.37 | 50.0 | 85.85 | 90.13 | 60/78 | 52/68 |
| Dialogue | 80.11 | 77.21 | 58.16 | 80.06 | 54.17 | 85.14 | 90.13 | 49/65 | 43/57 |
| MMR | 80.92 | 78.05 | 60.28 | 80.06 | 50.0 | 86.44 | 90.81 | 20/20 | 18/19 |
| Calendar | 80.66 | 77.86 | 59.22 | 81.0 | 51.04 | 85.97 | 90.36 | 10/15 | 10/14 |
| Extraction | 80.66 | 78.12 | 59.57 | 79.13 | 50.0 | 87.16 | 89.46 | 52/57 | 48/48 |
| Fan-out | 80.06 | 77.14 | 59.22 | 79.13 | 47.92 | 85.73 | 90.13 | 16/33 | 15/30 |

All category values are percentages. Paired gains and losses compare each question to the same library answer grade. Terra used the original prompt on every tenth question in each history starting with index zero. The pilot control uses those exact same 202 questions, including 159 standard. Terra lost two standard answers so we stopped at the screen. Every other condition covers the full dataset.

### Interpretation

Keep the current library. The revised prompt improved open-domain accuracy but lost eight standard answers overall. Routing gained one standard answer. Retrying explicit abstentions with the revised instructions gained 11 standard answers, lost 11 adversarial answers and required 502 extra reads. Even a perfect fix for all 107 incorrect explicit standard abstentions would reach only 1,310/1,540 (85.06%).

The two reader changes that improved standard accuracy were combined in both directions. Their union gained nine standard answers, three fewer than the sum of their independent gains. Their intersection sent nine retries, gaining three open-domain answers without losses. Those three answers are too little evidence for a production change.

No tested retrieval change increased standard accuracy. Extraction traded 48 gains for 48 losses and used cached vectors beyond the permanent table. The weekday and relative-date expansion gained two temporal answers but lost four standard answers overall. MMR traded 20 overall gains for 20 losses. Bringing back prior dialogue and searching for a name mentioned just once lost 14 and 15 standard answers on net. The local cross-encoder increased latency substantially. None qualified for the combined run.

Even selecting a correct answer whenever any full run got one would yield 1,312/1,540 (85.19%). Every full run missed 80 multi-hop, 40 temporal, 32 open-domain and 76 single-hop questions in common (228 total). Reaching 90% requires solving at least 74 of these even with perfect selection on everything else. This retrospective calculation uses the grades and only bounds selection among these observed answers.

### Query cost

| Variant | Changed packets | Median / p95 ms | Tokens / packet | Tokens / question | Extra reads | API calls | USD | USD incl. reservations | Peak batch USD |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Luna baseline | 0 | 4.67 / 7.1 | 1978.22 | 1978.22 | 0 | 0 | 0 | 0 | 0 |
| Luna pilot | 0 | 4.51 / 6.51 | 1976.5 | 1976.5 | 0 | 0 | 0 | 0 | 0 |
| Terra pilot | 0 | 4.51 / 6.51 | 1976.5 | 1976.5 | 0 | 293 | 0.261185 | 0.2611855 | 0.03102425 |
| Revised prompt | 0 | 4.67 / 7.1 | 1978.22 | 1978.22 | 0 | 2679 | 0.333878 | 0.33387868 | 0.0345135 |
| Route inference | 0 | 4.67 / 7.1 | 1978.22 | 1978.22 | 0 | 0 | 0.0 | 0.0 | 0.0 |
| Retry abstentions | 0 | 4.67 / 7.1 | 1978.22 | 2478.48 | 502 | 0 | 0.0 | 0.0 | 0.0 |
| Route ∩ retry | 0 | 4.67 / 7.1 | 1978.22 | 1986.92 | 9 | 0 | 0.0 | 0.0 | 0.0 |
| Route ∪ retry | 0 | 4.67 / 7.1 | 1978.22 | 2469.78 | 493 | 0 | 0.0 | 0.0 | 0.0 |
| MiniLM | 1986 | 236.57 / 350.21 | 1976.31 | 1976.31 | 0 | 2618 | 0.318695 | 0.31869498 | 0.03327186 |
| Dialogue | 1986 | 5.0 / 7.51 | 1976.57 | 1976.57 | 0 | 2602 | 0.317598 | 0.40914961 | 0.04722661 |
| MMR | 731 | 5.5 / 8.48 | 1976.57 | 1976.57 | 0 | 1015 | 0.124189 | 0.20400752 | 0.0291389 |
| Calendar | 443 | 5.0 / 9.91 | 1981.77 | 1981.77 | 0 | 570 | 0.071394 | 0.13760226 | 0.0233067 |
| Extraction | 1986 | 7.51 / 10.59 | 1972.92 | 1972.92 | 0 | 2623 | 0.319189 | 0.42742493 | 0.04744821 |
| Fan-out | 670 | 5.08 / 8.1 | 1977.43 | 1977.43 | 0 | 942 | 0.115451 | 0.20428022 | 0.0286248 |

The local timings in milliseconds include Table ranking and packing with warm embeddings, measured one conversation at a time. Each variant shares the same measured initial rank time. MiniLM adds actual CPU scoring time measured separately, including tokenization. Machine load and concurrent benchmark work affect these numbers. They exclude reader, judge, network and ingestion time. MMR keeps the Q4 blocks in memory. Extraction uses the original cached sentence vectors, which are unavailable from the production table alone.

Evidence counts use tiktoken `o200k_base` on the exact rendered packet. The second token column counts repeated reads of that same packet. Instructions, questions and completions are excluded. Calls count new successful reader and judge requests together. A zero means cache replay. Every proposed policy would normally need one reader per question plus the listed retries. The benchmark judge is separate from serving. USD estimates use the runner's token rates and rounded per-run logs. The conservative accounting includes failed and canceled requests at their full reservations, including rate-limit retries. No new embedding API calls were necessary.

The runner recorded 13,342 new successful requests and an estimated $1.8616 in usage. Including outstanding reservations for unsuccessful attempts brings the conservative total to $2.2962. The highest cumulative batch including retries was $0.047448.

### Design and reproduction

- The revised prompt adds inference, date arithmetic, attribution and list checks. Routing uses that prompt for questions containing would, could, might, likely, probably, plausible or think. Retry re-reads the same packet with the revised prompt after an explicit insufficient-information answer. The union routes first and retries remaining baseline abstentions. The intersection retries only abstentions matching the routing rule. These exploratory policies use no category or answer labels. Their gains were measured on the same dataset used to develop them.
- The cross-encoder scores 64 hybrid candidates with [MS MARCO MiniLM L-2](https://huggingface.co/cross-encoder/ms-marco-MiniLM-L-2-v2) locally on CPU, sorting those hits before the usual packing step. Each pair includes the question and attributed message. The remaining order stays intact.
- Dialogue reconstruction promotes the previous speaker turn for short or ambiguous replies in the top 32, respecting session boundaries. MMR greedily selects 64 of 128 candidates using rank plus 100 times maximum chunk cosine on list and relationship questions. Fan-out runs one extra local BM25 search on complex questions when a new capitalized name appears only once among the first 12 hits. That naming heuristic can also match ordinary capitalized words.
- Temporal questions receive weekday headers and dates for today, yesterday, tomorrow, last weekday and numeric days ago. The runner repacks after expansion to stay within budget. Extraction selects the highest cosine sentence and its more relevant neighbor for compressible messages with at least three sentences among the first 120 candidates, preserving the verbatim window.

The benchmark uses a Go overlay for private candidate access. Build from the repo root. Start with the cached library replay, then run these commands in PowerShell. Place the cross-encoder's `tokenizer.json` and `onnx/model_quint8_avx2.onnx` in `.locomo/ce/` by filename. Python dependencies are numpy, tokenizers, onnxruntime and tiktoken.

```powershell
New-Item -ItemType Directory -Force .locomo/probes | Out-Null
git show ef0a7b5:focus.go | Set-Content -Encoding utf8NoBOM .locomo/probes/legacy.txt
go build '-overlay=cmd/locomo/probes/overlay.json' -o .locomo/probes/prepare.exe ./cmd/locomo
$flags = '-mode focused -kib 8 -read -openai -qwen -n 0'.Split(' ')
$env:PROBES = ''
.locomo/probes/prepare.exe @flags -focus-trial probe-prepare -trial-batch 0 -budget 0
python cmd/locomo/probes/cross.py
$env:PROBES = 'cross dialogue mmr time extract fan'
.locomo/probes/prepare.exe @flags -focus-trial probe-prepare -trial-batch 0 -budget 0
go build -o .locomo/probes/run.exe ./cmd/locomo
.locomo/probes/run.exe @flags -focus-trial probe-cross -trial-batch 1 -budget 0
python cmd/locomo/probes/report.py
```

The example replays the first cross-encoder batch. Use batches 1–10 for prompt, cross, dialogue, mmr, time, extract and fan. Use 1, 11, …, 91 for terra and 0 for route, retry, pair and select after caching prompt. Prefix each with `probe-`. Capture each run's output in `.locomo/probes/<name>-<batch>.log` without the prefix and add a unique suffix for retries. The report adds reservations across attempts. Offline runs use zero budget. Fresh runs require a positive cap below $0.10 and any retries must deduct previous reservations. Keep earlier logs for cost reporting.

## Memori facts and linked summaries at 8 KiB

All five conditions used the same 1,986 questions, Qwen3 Embedding 8B via OpenRouter, and direct OpenAI GPT-6 Luna Flex for reading and grading. The standard subset excludes 446 adversarial questions. The cached library control uses 512-dimensional VECTOR8 messages and Q4 chunks.

| Variant | Correct / 1,986 | Accuracy | Standard / 1,540 | Multi-hop / 282 | Gains / losses | Mean tokens | Total tokens |
|---|---:|---:|---:|---:|---:|---:|---:|
| A `library` | 1607 | 80.92% | 1203 | 170 | 0 / 0 | 1978.22 | 3928749 |
| B `memori-facts` | 1278 | 64.35% | 853 | 88 | 85 / 414 | 187.09 | 371557 |
| C `memori-context` | 1436 | 72.31% | 1011 | 109 | 89 / 260 | 434.48 | 862883 |
| D `memori-full` | 1496 | 75.33% | 1080 | 124 | 104 / 215 | 1126.64 | 2237506 |
| E `memori-chunks` | 1609 | 81.02% | 1202 | 169 | 66 / 64 | 1836.31 | 3646913 |

E gained three adversarial answers and lost one standard answer on net. Its two extra correct answers and 7.2% token saving provide little reason to add summary generation. Keep the LLM-free library default.

Token counts measure the actual rendered evidence with tiktoken `o200k_base`, including dates and labels. They exclude instructions, questions, generation, grading and upstream preparation. These are controlled runner comparisons using [Memori's precomputed data](https://github.com/lborro/memori-aa-data/blob/main/advanced_augmented_memories.json). The [Memori notebook](https://github.com/MemoriLabs/Memori/blob/main/benchmarks/02_run_benchmark.ipynb) uses different models and grading. Our runner made no ingestion generation calls. Only A works directly from raw conversations without externally generated material.

* B–D embed and lexically index each of 3,681 facts with its contextual description. Fuse the top 20 positive BM25 hits and top 20 cosine hits (512 dimensions) with equal reciprocal rank weights and offset 60. B shows the ten selected dated facts, C adds their descriptions and D adds complete linked summaries.
* E uses Memo's public retrieval with 6,144 bytes for chunks. D and E add complete summaries in descending order of retained line count per date until no more fit. Dates uniquely identify sessions within each history. All 272 session timestamps match the source.

The runner accounted for $0.828040030 across 40 paid batches including reruns, or $0.863633530 including a failed DNS reservation. The highest cumulative batch was $0.050704 including that reservation. During verification, 11 questions had different fact lists across variants. Replaying affected batches with the final embedding cache aligned all ten facts for every question. One grade for C (conv-42 index 35) changed from correct to incorrect on cache replay with identical evidence and answer. The table uses the final replay. All four experimental variants matched their final batch evidence, answers and grades on full offline replay.

To replay, save the [augmented JSON](https://raw.githubusercontent.com/lborro/memori-aa-data/main/advanced_augmented_memories.json) as `.locomo/memori-aa-review.json` (SHA-256 `80d1ad854f0b33e5ba064ce562bf630fdf12eeb290207dfaaafa9c1c04bf3e13`). Run each variant with batch 0 for offline replay. For fresh runs of B–E use batches 1–10 separately with `-budget 0.095`. The Python report expects the library batch 0 and all ten individual batches per variant, and requires tiktoken.

```sh
go run ./cmd/locomo -mode focused -kib 8 -read -openai -qwen -n 0 -focus-trial memori-full -trial-batch 0 -budget 0
python cmd/locomo/augmented.py
```

## Message vector width with 512-dimensional Q4 chunks

The library now uses 512 dimensions for both the VECTOR8 message index and the packed Q4 chunks. The runner tested wider message vectors by pooling longer prefixes of the same Qwen3 sentence embeddings over the original sentence ranges. The partitioner and Q4 chunk scorer always used 512 dimensions. All trials used 17,111 sentence inputs, 5,882 messages, 11,012 chunks and the same 8 KiB evidence budget.

| Message width | Correct / 1,986 | Accuracy | Gains / losses vs 512 | Multi-hop / 282 | Estimated MiB | Median / p95 retrieval ms | Incremental USD |
|---|---:|---:|---:|---:|---:|---:|---:|
| 512 | 1,607 | 80.92% | — | 170 | 6.64 | 3.98 / 5.00 | cached |
| 1,024 | 1,592 | 80.16% | 46 / 61 | 160 | 9.51 | 4.00 / 5.02 | 0.316026755 |
| 2,048 | 1,592 | 80.16% | 49 / 64 | 163 | 15.26 | 4.00 / 5.50 | 0.317787678 |
| 4,096 | 1,597 | 80.41% | 57 / 67 | 160 | 26.74 | 4.71 / 6.01 | 0.314329123 |

The paired 95% bootstrap intervals for accuracy differences against 512 all include zero (ten histories, 10,000 draws, Python Random seed 42, weighted by question count). Larger vectors showed no reliable advantage. Payload estimates include attributed text, one byte per message dimension and 289 bytes per chunk, excluding Table overhead. Timings are a single local runner measurement of Table search through evidence packing with cached query vectors, rotating the order of the four widths for each question. They exclude ingestion, API calls and grading. The runner holds the secondary index in memory.

Direct OpenAI Luna Flex handled reading and grading. All OpenRouter Qwen3 vectors came from cache. The 30 batches cost $0.948143556 combined, peaking at $0.033071758 per batch. Offline replay matched all 5,958 evidence strings and grades. One duplicated question in the 2,048-dimensional run (conv-48 indices 67 and 96) replayed with the other cached answer wording. Maximum evidence was 8,192 bytes.

For offline replay use batch 0. Paid runs use batches 1 through 10 separately with `-budget 0.095`.

```powershell
foreach ($v in 'q4-512','q4-m1024','q4-m2048','q4-m4096') {
    go run ./cmd/locomo -mode focused -kib 8 -read -openai -n 0 -focus-trial "raw-next-unit-$v" -trial-batch 0 -budget 0
}
```

## Q4 and Q8 chunk vectors at 8 KiB

All four trials used the same 1,986 text-only LoCoMo questions and the same semantic partitions, 512-dimensional VECTOR8 message vectors, ranking rules, reader and grader. Only the secondary chunk encoding and query prefix width changed. The runner encodes the original chunk sum with kelindar/floats v0.3.3 and scores the packed vector directly against the float32 query. Each variant uses 17,111 sentence inputs, 5,882 derived message vectors and 11,012 chunk vectors.

| Chunk format | Correct | Accuracy | Gains / losses vs library | Multi-hop / 282 | Bytes per chunk | Estimated MiB | Incremental USD |
|---|---:|---:|---:|---:|---:|---:|---:|
| Library int8, 256d | 1,608 | 80.97% | — | 164 | 261 | 6.35 | cached |
| Q4, 256d | 1,592 | 80.16% | 38 / 54 | 162 | 145 | 5.13 | 0.308324419 |
| Q8, 256d | 1,602 | 80.66% | 25 / 31 | 162 | 273 | 6.47 | 0.152547282 |
| Q4, 512d | 1,607 | 80.92% | 57 / 58 | 170 | 289 | 6.64 | 0.298471446 |
| Q8, 512d | 1,605 | 80.82% | 57 / 60 | 166 | 545 | 9.33 | 0.122919826 |

Storage estimates include 767,852 attributed text bytes, 512 bytes per message vector, packed chunk bytes and one sentence count byte per chunk. They exclude Table overhead and temporary copies. Q4 at 512 dimensions tied the library on standard questions (1,203/1,540) and lost one adversarial answer overall. Its paired 95% bootstrap interval versus the library was −1.08 to +0.93 percentage points across ten histories (10,000 draws, Python Random seed 42, weighted by question count).

The 40 batches used direct OpenAI Luna Flex for answering and grading and cached OpenRouter Qwen3 Embedding 8B vectors. Total incremental spend was $0.882262973 with a maximum of $0.032257012 against a $0.095 cap. The baseline replay matched the original 80.97% trial. All 7,944 evidence strings, answers and grades matched offline replays. Peak evidence was 8,192 bytes for every trial.

For offline replay use batch 0. Paid evaluation uses batches 1 through 10 separately with `-budget 0.095`.

```powershell
foreach ($v in 'q4-256','q8-256','q4-512','q8-512') {
    go run ./cmd/locomo -mode focused -kib 8 -read -openai -n 0 -focus-trial "raw-next-unit-$v" -trial-batch 0 -budget 0
}
```

## Public library replay

The public `Record` and `Answer` path matched the 512-dimensional Q4 trial on every evidence string, answer and grade. On the 1,986 text-only LoCoMo questions it scored **1,607/1,986 (80.92%)** overall, 1,203/1,540 on standard questions and 404/446 on adversarial questions. Peak evidence was 8,192 bytes. The runner used one stream per session, cached Qwen3 embeddings and cached Luna answers and grades. The replay incurred zero additional API spend.

The library stores 5,882 derived 512-dimensional VECTOR8 message vectors and 11,012 compact 512-dimensional Q4 chunks in one Table. Each chunk takes 289 bytes including a one-byte sentence count. Estimated text and vector payload is 6.64 MiB before Table metadata. Historical library comparisons describe the implementation at the time of each experiment. The preceding int8 library scored 1,608/1,986 (80.97%) and used 6.35 MiB.

```sh
go run ./cmd/locomo -focus-trial library -trial-batch 0 -mode focused -kib 8 -read -openai -n 0 -budget 0
```

## Compact semantic chunks at 8 KiB

The fixed semantic partition baseline replayed at 1,601 of 1,986 correct. All four trials kept the same reader, grader, partition objective, lexical scoring and packing. Gains and losses are paired by history and question index.

| Trial | Correct | Accuracy | Gains / losses | Embedding inputs | Stored vectors | Estimated MiB | Incremental USD |
|---|---:|---:|---:|---:|---:|---:|---:|
| Fixed semantic chunks | 1,601 | 80.61% | — | 22,993 | 16,894 | 9.07 | cached |
| 1. Derived message vectors | 1,597 | 80.41% | 68 / 72 | 17,111 | 16,894 | 9.07 | 0.320664187 |
| 2. Selective splitting | 1,590 | 80.06% | 66 / 77 | 18,918 | 12,198 | 6.74 | 0.324535305 |
| 3. Compact chunks | 1,589 | 80.01% | 52 / 64 | 22,993 | 16,894 | 6.33 | 0.320952104 |
| 1 + 3. Derived messages and compact chunks | 1,608 | 80.97% | 79 / 72 | 17,111 | 16,894 | 6.33 | 0.319226082 |

1. Embed sentences only. Normalize each partitioned chunk vector, sum with equal weights, then normalize the result to obtain the 512-dimensional message vector stored in Table. This saves 5,882 provider inputs. The derived message vectors remain in the storage count.
2. Embed every message and only embed sentences for messages with at least three sentences. Keep the partitioned chunks for the 2,500 messages with adjacent sentence cosine below 0.65 somewhere in the message. Other messages retain their independent rank and lexical excerpts.
3. Partition at 512 dimensions and retain only the first 256 dimensions of each chunk for cosine retrieval. The combined variant derives message vectors before truncation.

The estimated payload includes 767,852 attributed text bytes, 5,882 VECTOR8(512) message vectors and either 520 or 260 bytes per in-memory chunk including scales. It excludes Table metadata, indexes, working copies and Go overhead. Embedding inputs exclude queries and count texts before batching or cache reuse. All variants use Qwen3 Embedding 8B via OpenRouter, with no generative ingestion or Decisions.

The combination gained five multi-hop and five single-hop answers, lost two temporal and one adversarial answer, and tied on open-domain. A paired bootstrap over ten histories (10,000 draws, Python Random seed 42, weighted by question count) gave a 95% interval of −0.60 to +1.21 percentage points versus baseline. The storage savings are clear. The accuracy difference remains uncertain.

Direct OpenAI Luna Flex answered and graded. The 40 invocations cost $1.285377678 combined including cache reuse, with a maximum of $0.034553742 against a $0.095 cap. Offline replay matched all 7,944 evidence strings and grades. One answer differed in phrasing for compact chunks alone, where conv-48 indices 42 and 91 repeated the same prompt and the cache retained the response from index 91. Peak evidence was 8,192 bytes for every variant.

For offline replay use batch 0 below. Paid evaluation uses batches 1 through 10 separately with `-budget 0.095`.

```powershell
foreach ($v in 'derived','long','small','derived-small') {
    go run ./cmd/locomo -mode focused -kib 8 -read -openai -n 0 -focus-trial "raw-next-unit-$v" -trial-batch 0 -budget 0
}
```

## Semantic chunks inside messages at 8 KiB

All three trials keep the same 5,882 independent 512-dimensional message vectors in Table. They embed all 17,111 speaker-attributed sentences once using cached OpenRouter Qwen3 embeddings and no generation or Decisions. The runner averages reciprocal ranks for the message and its best matching span. It uses the winning span as the excerpt for lower-ranked messages. BM25, speaker routing, byte packing, direct OpenAI Luna Flex reader and grader stay fixed. All trials cover 1,986 questions.

| Method | Correct | Accuracy | Multi-hop / 282 | Embedding inputs | Stored vectors | Estimated MiB |
|---|---:|---:|---:|---:|---:|---:|
| Independent messages | 1,574 | 79.25% | 150 | 5,882 | 5,882 | 3.60 |
| Individual sentences | 1,580 | 79.56% | 169 | 22,993 | 22,993 | 12.09 |
| Fixed semantic chunks | 1,601 | 80.61% | 159 | 22,993 | 16,894 | 9.07 |
| Query-time windows | 1,593 | 80.21% | 168 | 22,993 | 22,993 | 12.09 |
| Dual logical with Decisions | 1,605 | 80.82% | 169 | 8,291 | 8,291 | 6.95 |

The individual-sentence control ranks each sentence separately. Fixed chunks use dynamic programming within each message to maximize the sum of pairwise cosine similarities minus 0.65 per pair within each chunk, capped at three consecutive sentences. The index stores 11,012 quantized sums of normalized sentence vectors alongside the messages. Query-time windows score every contiguous span of one to three sentences against the query using cosine similarity to that sum. All methods inherit the punctuation-based splitter. Storage counts unique attributed text, 512 bytes per primary vector and 520 per secondary vector, excluding temporary copies, indexes and metadata.

The fixed method gained 112 and lost 85 answers against independent messages, improving in eight histories. A paired bootstrap over ten histories (10,000 draws, Python Random seed 42, weighted by question count) gives a 95% interval of −0.22 to +2.95 percentage points. Against dual logical it gained 82 and lost 86. These are development comparisons on repeatedly evaluated histories.

The experiments adapt global partitioning from [QESChunker](https://arxiv.org/abs/2610.36557) and query-dependent boundaries from [QASC](https://arxiv.org/abs/2605.22834). We used no question–evidence supervision and scored bounded windows exhaustively. [Caspari et al.](https://arxiv.org/abs/2608.16586) motivate comparing costs alongside accuracy.

All 5,958 evidence strings, answers and grades matched zero-budget replay. Peak evidence was 8,192 bytes. Accounted costs were $0.330980096 for sentences, $0.471563418 for fixed chunks and $0.320570536 for windows. Total $1.123114050 includes retained failure reservations and two separate recovery runs ($0.008807001 and $0.008412700) after connection errors interrupted fixed batches 2 and 3. The highest individual invocation was $0.093909660. Including recovery, those two logical shards exceeded $0.10 each.

For offline replay use batch 0. Paid evaluation uses batches 1 through 5 separately with `-budget 0.095`.

```powershell
foreach ($v in 'spans','partition','window') {
    go run ./cmd/locomo -mode focused -kib 8 -read -openai -n 0 -focus-trial "raw-next-unit-$v" -trial-batch 0 -budget 0
}
```

## Query-time context at 512 dimensions and 8 KiB

Both trials store one speaker-attributed message and one VECTOR8(512) per row. They normalize the first 512 dimensions of each cached Qwen3 vector. Ingestion uses no grouping, Decisions or generation. Both keep the same BM25, speaker weighting, neighbor promotion, compression, reader and grader.

| Trial | Correct / 1,986 | Accuracy | Embedding inputs | Stored vectors | Estimated MiB | Incremental USD |
|---|---:|---:|---:|---:|---:|---:|
| Dual logical baseline | 1,605 | 80.82% | 8,291 | 8,291 | 6.95 | cached |
| Independent messages | 1,574 | 79.25% | 5,882 | 5,882 | 3.60 | 0.325645656 |
| Query-time pooling | 1,568 | 78.95% | 5,882 | 5,882 | 3.60 | 0.324070109 |

Pooling computes cosine similarity against the sum of the previous, current and next vectors within a session, weighted 1, 2 and 1. It averages the pooled and independent reciprocal ranks before lexical fusion. Compared with independent messages, pooling fixed 71 answers and lost 77. Net changes were 0 multi-hop, +8 temporal, −3 open-domain, −10 single-hop and −1 adversarial. Independent messages trailed dual logical by 31 answers, including 19 multi-hop.

Storage estimates count 767,852 bytes of attributed text plus 512 bytes per message, excluding Table overhead. All ten paid batches used direct OpenAI Luna Flex for answering and grading and cached OpenRouter Qwen3 embeddings. Total spend was $0.649715765 with a maximum of $0.065953107 per batch. Offline replay matched all 3,972 evidence strings, answers and grades. Peak evidence was 8,192 bytes in both trials.

For offline replay use batch 0 below. Paid evaluation uses batches 1 through 5 separately with `-budget 0.095`.

```powershell
foreach ($v in 'message','late') {
    go run ./cmd/locomo -mode focused -kib 8 -read -openai -n 0 -focus-trial "raw-next-unit-$v" -trial-batch 0 -budget 0
}
```

## Semantic message grouping at 8 KiB

All four variants used the full 1,986-question LoCoMo set. The dual logical baseline replayed at 1,605 correct. Gains and losses compare answers at the same conversation and question index.

| Trial | Correct | Accuracy | Gains / losses | Embedding inputs | Stored vectors | Estimated MiB | Incremental USD |
|---|---:|---:|---:|---:|---:|---:|---:|
| Dual logical | 1,605 | 80.82% | — | 8,291 | 8,291 | 6.95 | cached |
| A · Adjacent | 1,526 | 76.84% | 70 / 149 | 5,882 | 3,032 | 2.22 | 0.323456779 |
| B · Running centroid | 1,536 | 77.34% | 79 / 148 | 5,882 | 2,568 | 1.99 | 0.322328809 |
| C · Adaptive | 1,525 | 76.79% | 69 / 149 | 5,882 | 2,994 | 2.20 | 0.323646507 |
| D · Centroid plus messages | 1,562 | 78.65% | 81 / 124 | 5,882 | 8,450 | 4.91 | 0.324039198 |

Each variant embeds each speaker-prefixed message once, normalizes the first 512 Qwen3 dimensions and stores the normalized sum for each group in Table as VECTOR8(512). Groups end at six turns or the session boundary. A compares consecutive messages and B compares the incoming message with the running centroid. Both join at cosine ≥0.65, near the median of cached adjacent similarities. C compares consecutive messages against the mean of up to four preceding similarities within the session, starting at 0.65. D reuses B's groups and averages reciprocal ranks for group and individual message matches. It keeps all 5,882 message vectors in memory at 520 bytes each including quantization scales.

Inputs count transcript embeddings before caching, excluding queries and locally computed centroids. Estimated storage includes attributed text and vector payloads only. All variants retain the original turns, lexical scoring, speaker and neighbor weighting, and chronological packing. They use no Decisions or generated text at ingestion. Lower-ranked messages use lexical excerpts. The reference also changes vector width and uses Decisions-selected sentence vectors for ranking and excerpts, so the difference from the reference cannot be attributed solely to grouping.

D gained 26 correct answers over B. Against dual logical, D lost 22 net multi-hop answers, 7 temporal, 13 single-hop and 4 adversarial, and gained 3 open-domain. Direct OpenAI Luna Flex answered and graded. All OpenRouter Qwen3 embeddings came from cache. The 20 batches cost $1.293471293 total with a maximum of $0.065513262. Offline replays matched all 7,944 evidence strings, answers and grades. Peak evidence was 8,192 bytes in every variant.

For offline replay, use the following command. For paid evaluation replace batch 0 with each of 1 through 5 and set the budget to 0.095 per invocation.

```powershell
foreach ($v in 'adjacent','centroid','adaptive','retain') {
    go run ./cmd/locomo -mode focused -kib 8 -read -openai -n 0 -focus-trial "raw-next-unit-$v" -trial-batch 0 -budget 0
}
```

## Decisions for logical grouping at 8 KiB

On all 1,986 LoCoMo questions, `raw-next-unit-decide` scored **1,595 (80.31%)** against **1,605 (80.82%)** for dual logical. It gained 66 answers and lost 76. Net changes were −2 multi-hop, 0 temporal, +3 open-domain, −5 single-hop and −6 adversarial.

Direct OpenAI Luna Decisions scored adjacent different-speaker turns within sessions, in batches of up to 64 pairs. It approved 5,359 of 5,610 boundaries at probability ≥0.5 with zero refusals. Taking the earliest available non-overlapping pair yielded 2,780 pairs and 322 singletons. Only the grouping rule changed. The same 1,024-dimensional primary vectors, 3,904 selected sentence vectors, ranking, reader and grader were used. The representation shrank from 8,291 to 7,006 embeddings and from 6.95 to 5.70 MiB using the payload estimate below.

Total accounted spend was $0.455081238 including an interrupted ingestion run ($0.093654800), a 100-question pilot ($0.054482086) and five full evaluation batches ($0.306944352 combined). Each invocation was capped at $0.095. OpenRouter handled only Qwen3 embeddings. The pilot did not add questions to the score. Offline replay matched every evidence string, answer and grade, with peak evidence of 8,192 bytes.

```powershell
go run ./cmd/locomo -mode focused -kib 8 -read -openai -n 0 -focus-trial raw-next-unit-decide -trial-batch 0 -budget 0
```

## Logical exchanges and sentence-only storage at 8 KiB

Each variant covered all 1,986 LoCoMo questions with the same reader, grader and evidence limit. The reference is the Decisions-filtered sentence benchmark below, replayed at 1,623 correct. Gains and losses are paired against that run.

| Trial | Correct | Accuracy | Gains / losses | Embeddings | Text MiB | Vector MiB | Total MiB | Incremental USD |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| Filtered sentence reference | 1,623 | 81.72% | — | 9,786 | 0.73 | 24.91 | 25.64 | cached |
| Sentence only | 1,497 | 75.38% | 75 / 201 | 3,904 | 0.28 | 1.91 | 2.18 | 0.322924720 |
| Logical exchanges | 1,558 | 78.45% | 65 / 130 | 4,387 | 0.73 | 4.28 | 5.02 | 0.327119623 |
| Filtered exchanges | 1,502 | 75.63% | 68 / 189 | 2,165 | 0.50 | 2.11 | 2.61 | 0.324785986 |
| Selective embedding | 1,520 | 76.54% | 67 / 170 | 2,165 | 0.73 | 2.11 | 2.85 | 0.321748916 |
| Dual logical | 1,605 | 80.82% | 58 / 76 | 8,291 | 0.73 | 6.22 | 6.95 | 0.324148662 |

The deterministic grouping pairs a turn containing a question mark with the immediate reply by a different speaker in the same session. Each turn belongs to one group. Unpaired turns stand alone. Each turn inherits the vector rank of its group before BM25, speaker weighting and turn-level packing. The grouping changes the unit of storage and embedding. It does not force both sides of an exchange into the final context.

- Sentence only stores one speaker-attributed row per retained sentence with a 512-dimensional VECTOR8 vector. No parent text is available for retrieval.
- Logical exchanges store and embed the full group using 1,024 dimensions. This variant requires no Decisions.
- Filtered exchanges keep a complete group if any sentence passed the original 0.5 Decisions threshold. The full retained group is embedded.
- Selective embedding stores all exchanges and embeds only the retained portions of each group. The 2,222 groups without retained sentences have no vector and remain eligible for lexical and neighbor retrieval.
- Dual logical combines 4,387 full exchange vectors with 3,904 selected sentence vectors. The reference instead uses 5,882 contextual 4,096-dimensional message vectors plus the same 3,904 sentence vectors. The comparison changes both granularity and primary dimensions.

The storage columns estimate unique UTF-8 narrative bytes (including speaker labels) and vector payloads, rounded independently. Primary VECTOR8 payloads count one byte per dimension. Secondary sentence vectors count 520 bytes each including scales. The latter are held in memory outside Table. Totals exclude keys, timestamps, duplicate text in working memory, metadata, indexes and write history. The benchmark counts vectors in the representation, excluding queries.

Direct OpenAI Luna Flex answered and graded. Decisions variants reused the exact direct OpenAI Luna Decisions cache from the reference. OpenRouter handled only Qwen3 Embedding 8B. The 25 batches cost $1.620727907 including cache reuse, with a maximum of $0.067457335 against a $0.095 per-batch cap. All 9,930 evidence strings, answers and verdicts matched zero-budget replays. Peak evidence was 8,192 bytes for each variant.

```powershell
foreach ($v in 'sentence','logical','filter','select','dual') {
    go run ./cmd/locomo -mode focused -kib 8 -read -openai -n 0 -focus-trial "raw-next-unit-$v" -trial-batch 0 -budget 0
}
```

For paid runs, prepare the Decisions cache as described below and run batches 1–5 separately with `-budget 0.095`.

## Sentence vectors and selective indexing at 8 KiB

Each trial answered all 1,986 LoCoMo questions with the library's speaker-selective packing, reader and grader. The original 5,882 contextual message vectors remain in Table. The benchmark adds a temporary in-memory sentence index per history. It uses the first 512 dimensions of speaker-prefixed Qwen3 Embedding 8B sentence vectors, quantized to signed bytes in two blocks of 256 values, with one float32 scale per block. Cosine similarity uses the first 512 dimensions of the existing question vector. No additional query embedding is required.

| Trial | Correct | Accuracy | Gains / losses vs library | Multi-hop / 282 | Temporal / 321 | Open / 96 | Single-hop / 841 | Adversarial / 446 | QA USD |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Library | 1,593 | 80.21% | — | 155 | 257 | 50 | 722 | 409 | cached |
| Sentence ranking | 1,603 | 80.72% | 76 / 66 | 160 | 260 | 50 | 725 | 408 | 0.323263899 |
| Semantic excerpts | 1,590 | 80.06% | 78 / 81 | 148 | 263 | 48 | 729 | 402 | 0.330144799 |
| Both | 1,619 | 81.52% | 103 / 77 | 166 | 261 | 53 | 730 | 409 | 0.330308049 |
| Both with Decisions | 1,623 | 81.72% | 99 / 69 | 176 | 259 | 49 | 729 | 410 | 0.324811196 |

Ranking averages the reciprocal ranks of the contextual message and its best matching sentence before the existing BM25 fusion and speaker routing. Excerpt selection replaces only text that would have been compressed. The combined trial uses both changes. These three trials use no generative model at ingestion.

The fourth trial uses direct OpenAI GPT-6 Luna Decisions before sentence embedding. It submits up to 64 sentences per request with one predicate per sentence, using only transcript text and speaker names. It keeps probabilities of at least 0.5 and retains refused items (none observed). Messages without a selected sentence keep their original vector score and lexical excerpt. This trial requires an ingestion model call. The ranking among sentence matches uses only messages with retained sentences.

| Index | Sentence vectors | Total vectors | Estimated vector payload |
|---|---:|---:|---:|
| Library | 0 | 5,882 | 22.98 MiB |
| All sentences | 17,111 | 22,993 | 31.46 MiB |
| Decisions | 3,904 | 9,786 | 24.91 MiB |

Payload estimates count 4,096 bytes per message and 520 bytes per sentence. They exclude text, Table overhead and Go allocations. Filtering removed 77.2% of the sentence vectors and 57.4% of total vectors. Against the unfiltered combination, it gained 68 answers and lost 64. A paired bootstrap across ten histories gives a 95% interval of −0.48 to +0.94 percentage points for the difference (10,000 draws, Python Random seed 42, weighted by question count). The storage savings are clear. The additional accuracy gain is uncertain.

Direct OpenAI Luna Flex handled answers and grading. OpenRouter supplied only Qwen3 embeddings. Preparing the filtered index cost $0.290541410 across five batches, including $0.289722 for Decisions and about $0.000819 for embeddings. The unfiltered embeddings were already cached, so these are incremental costs. Total accounted spend across the five preparation and twenty QA batches was $1.599069353. The largest batch cost $0.068343010 against a $0.095 cap. Peak reader evidence was 8,192 bytes. Offline replays reproduced every context, answer and grade. Ranking-only and combined contexts also matched the earlier 512-dimensional evidence probe exactly.

Replay from cache with the following commands. For uncached preparation use the same pairs with `-budget 0.095`. For uncached QA use separate batches 1 through 5 with the same cap.

```powershell
foreach ($ids in 'conv-26,conv-30','conv-41,conv-42','conv-43,conv-44','conv-47,conv-48','conv-49,conv-50') {
    go run ./cmd/locomo -decisions -mode sentences -kib 8 -openai -n 0 -only $ids -budget 0
}
foreach ($v in 'rank','excerpt','both','gate') {
    go run ./cmd/locomo -focus-trial "raw-next-sentence-$v" -trial-batch 0 -mode focused -kib 8 -read -openai -n 0 -budget 0
}
```

## Query planning and iterative recall at 8 KiB

This pilot uses the same 18 questions from each of ten histories, including 140 standard and 40 adversarial questions. The library replay matched its full run on those indices. The 85% threshold here is 153/180. These results describe this development sample only.

| Variant | Correct / 180 | Accuracy | Gains / losses vs library | Multi-hop correct | Incremental USD |
|---|---:|---:|---:|---:|---:|
| Library | 144 | 80.00% | — | 14 | cached |
| Semantic expansion | 143 | 79.44% | 5 / 6 | 14 | 0.037385262 |
| Query decomposition | 141 | 78.33% | 2 / 5 | 12 | 0.022502494 |
| Date diversity | 139 | 77.22% | 3 / 8 | 13 | 0.030003206 |
| Iterative recall | 139 | 77.22% | 6 / 11 | 11 | 0.023432836 |
| Combined | 135 | 75.00% | 4 / 13 | 10 | 0.024595245 |

Expansion asks Luna for related vocabulary. Decomposition asks for independent searches by person, event or facet. Each generates up to three phrases. Qwen3 embeds these in a batch. Each message gets its original reciprocal rank plus the mean reciprocal rank across the additional searches. Only source messages enter the reader evidence. Date diversity keeps the leading eight hits and adds eight rank positions per earlier hit on the same day to the remaining ranks.

Iterative recall reads at most 3 KiB and either answers immediately or requests targeted searches. The second read excludes previously shown turns and shares 5 KiB between prior evidence notes and new turns. The combined variant also asks for decomposition and expansion on follow-up and applies date diversity to the second ranking. Both keep the cumulative limit of 8,192 bytes, excluding instructions, question and model output except for notes fed back into the reader.

Iterative recall stopped early 161 times, scoring 126 versus 130 for the library on those questions. On the other 19 it scored 13 versus 14. Combined stopped early 155 times. None of the five variants fixed the five sampled multi-hop misses where a reference word occurred in a labeled message but was absent from the library context. This word check is a diagnostic and does not establish why the answer failed.

All runs reused the single raw message table architecture, with no generation at ingestion. Direct OpenAI GPT-6 Luna Flex handled planning, reading and grading. OpenRouter supplied only Qwen3 Embedding 8B. The five pilots accounted for $0.137919043 total with a $0.095 limit each. Replaying without spending reproduced all 100 trace and score files byte for byte.

```powershell
foreach ($v in 'library','raw-next-plan-expand','raw-next-plan-split','raw-next-plan-dates','raw-next-plan-recall','raw-next-plan-all') {
    go run ./cmd/locomo -mode focused -kib 8 -read -openai -n 0 -focus-trial $v -limit 18 -budget 0
}
```

## Decisions before compression at 8 KiB

The `raw-next-preserve` trial keeps library ranking, ingestion, reader and grading unchanged. Direct OpenAI GPT-6 Luna Decisions sees the question and the top 40 dated messages with the proposed excerpts marked. For each shortened message it scores whether omitted text adds necessary information. A probability of at least 0.5 restores the full message before byte packing. A refusal keeps the baseline excerpt. The reader still receives at most 8,192 bytes, with the separate Decisions input charged additionally.

| Variant | Correct / 1,986 | Accuracy | Standard / 1,540 | Adversarial / 446 | Gains / losses |
|---|---:|---:|---:|---:|---:|
| Speaker-selective library | 1,593 | 80.21% | 1,184 | 409 | — |
| Decisions preservation | 1,594 | 80.26% | 1,190 | 404 | 38 / 37 |

Of 40,741 candidate excerpts, 2,885 were restored and 38 predicates were refused. Reader evidence changed on 900 questions. The trial fixed 13 of 264 persistent misses, including 7 of 41 manually classified as likely compression failures. One extra correct answer overall does not justify adding this pass to the library.

The 20 batches accounted for $1.132672598 including retained reservations. Successful Decisions calls recorded $0.9732186. Direct OpenAI Luna Flex handled reading and grading. OpenRouter Qwen3 Embedding 8B vectors came from cache. The first attempt stopped on a refused predicate. Its $0.010065050 reservation-inclusive spend plus the resumed run under a reduced $0.084 cap came to $0.066933105, the largest batch total. Other batches had $0.095 caps. The full offline replay matched every batch context, answer and verdict.

```powershell
go run ./cmd/locomo -focus-trial raw-next-preserve -trial-batch 0 -mode focused -kib 8 -read -openai -n 0 -budget 0
```

For uncached runs, use batches 1 through 20 separately with `-budget 0.095`.

## Luna Decisions on speaker-selective memory at 8 KiB

Two [Decisions](https://developers.openai.com/api/docs/guides/decisions) policies used direct OpenAI GPT-6 Luna and replayed saved answers and grades for 1,986 questions. Neither policy saw grades, categories or references. Costs below cover only new Decisions requests.

| Policy | Correct | Accuracy | Gains / losses | Calls | USD |
|---|---:|---:|---:|---:|---:|
| Library | 1,593 | 80.21% | — | 0 | 0 |
| Question-only routing | 1,592 | 80.16% | 0 / 1 | 1,975 | 0.041672 |
| Always accept agreeing alternatives | 1,591 | 80.11% | 5 / 7 | 0 | 0 |
| Verify agreeing alternatives | 1,594 | 80.26% | 3 / 2 | 143 | 0.031773 |

Question-only routing chose the library 1,981 times, captions five times and sentence windows zero times. The verifier ran only when the caption and window answers matched each other exactly and differed from the library answer. It compared both answers against the original library evidence and switched 36 times. Each reader had its own 8 KiB limit. Live verification would require producing all three answers first. A one-answer gain does not justify that cost.

After replaying the library, caption and window trials with batch 0, replay the policies from cache with the commands below. The original paid runs used budgets of $0.095 and $0.053 respectively.

```powershell
go run ./cmd/locomo -decisions -mode focused -kib 8 -openai -n 0 -budget 0
go run ./cmd/locomo -decisions -mode consensus -kib 8 -openai -n 0 -budget 0
python -B -c "import sys; sys.path.insert(0,'cmd/locomo'); import grid; grid.packing(); grid.packing('consensus')"
```

## Sentence windows, supplied captions and answer synthesis at 8 KiB

All four trials kept the speaker-selective baseline, one embedding per message, LLM-free ingestion and the same grader. Each covered the same 1,986 LoCoMo questions. Gains and losses are paired against the library. The persistent subset contains 264 questions missed by the library and all five previous retrieval and reader variants.

| Trial | Correct | Accuracy | Gains / losses | Persistent fixes | Standard / 1,540 | Adversarial / 446 | USD |
|---|---:|---:|---:|---:|---:|---:|---:|
| Library | 1,593 | 80.21% | — | 0 | 1,184 | 409 | cached |
| Sentence window | 1,591 | 80.11% | 70 / 72 | 16 | 1,183 | 408 | 0.322670 |
| Captions | 1,577 | 79.41% | 70 / 86 | 25 | 1,172 | 405 | 0.330952 |
| Synthesis | 1,573 | 79.20% | 35 / 55 | 4 | 1,167 | 406 | 0.327763 |
| Combined | 1,593 | 80.21% | 85 / 85 | 34 | 1,190 | 403 | 0.326636 |

For compressed turns the window keeps the highest-scoring sentence and its predecessor, or the following sentence if the first wins. Captions append the supplied `blip_caption` before contextual embedding and count toward the byte limit. This gives the caption and combined trials additional information. Synthesis adds a checklist for combining evidence across dates to the existing single reader call. Its input evidence matched the library byte for byte.

Captions alone recovered 14 of 28 suspected caption cases. Windows recovered 10 of 41 suspected compression cases. Across all four trials, 51 distinct persistent misses were answered correctly at least once. The combined trial gained six standard answers and lost six adversarial answers on net. Keep the existing library default.

The 20 batches used direct OpenAI GPT-6 Luna Flex for reading and grading and OpenRouter only for Qwen3 Embedding 8B. Accounted spend was $1.308021744 including $0.00480685 for embeddings. The largest batch cost $0.070371668. Zero-budget replays matched every evidence string, answer and verdict. Each trial peaked at 8,192 evidence bytes.

```powershell
foreach ($v in 'window','caption','synthesis','joint') {
    go run ./cmd/locomo -focus-trial "raw-next-$v" -trial-batch 0 -mode focused -kib 8 -read -openai -n 0 -budget 0
}
```

For uncached runs use batches 1 through 5 separately with `-budget 0.095`.

## Raw message library

The public Record and Answer replay matched the speaker-selective compression trial on every evidence string, answer and grade across all 1,986 text-only LoCoMo questions. It scored **1,593/1,986 (80.21%)** overall, 1,184/1,540 on standard questions and 409/446 on adversarial questions. Peak evidence was 8,192 bytes. One stream and one Record call per session preserved dialogue boundaries. The replay used cached Qwen3 vectors and Luna responses and incurred zero additional API cost. Each of 5,882 messages has one embedding. The runner rejects generation during library ingestion.

The sections below describe experiments at the time they ran. The runner retains the previous episode implementation for historical comparisons.

### Pooling, packing, reading and expansion at 8 KiB

All five runner-only trials use the speaker-selective library baseline (1,593/1,986). They store one VECTOR8 per message, use no generation on writes, and use a single query embedding and reader call per uncached question. Each trial keeps the same Luna grading rubric. The evidence cap counts date headers and speaker labels.

- `raw-next-pool` embeds each turn independently. For each candidate, it computes cosine similarity to the weighted sum of the previous, current and following vectors with weights 1, 2 and 1 within a session. It averages the independent and pooled reciprocal ranks before lexical fusion. The second vector is temporary.
- `raw-next-adaptive` replaces the fixed verbatim windows. Strong semantic and keyword matches retain the full message. Other strong semantic matches get up to two sentences. Weaker matches or replies near strong hits get one sentence. Other turns and duplicate excerpts from the same speaker and day are skipped.
- `raw-next-reader` leaves retrieval unchanged. Luna returns compact evidence entries with speaker, date, fact and whether it was stated or inferred, then the answer, in one response.
- `raw-next-expand` chooses up to six uncommon terms from the six highest fused hits. Terms must occur outside the seed hits and be absent from the question. A second local BM25 pass contributes half the normal lexical weight before dialogue ranking.
- `raw-next-all` combines all four. The adaptive thresholds use the average of the two vector ranks in reciprocal form. The expansion terms come from the initial fused ranking.

| Variant | Correct / 1,986 | Accuracy | Gains / losses | Multi-hop | Temporal | Open | Single-hop | Adversarial | USD |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Library | 1,593 | 80.21% | — | 155 | 257 | 50 | 722 | 409 | cached |
| Pooled vectors | 1,573 | 79.20% | 68 / 88 | 154 | 255 | 48 | 713 | 403 | 0.327501261 |
| Adaptive packing | 1,541 | 77.59% | 57 / 109 | 129 | 252 | 50 | 700 | 410 | 0.328380695 |
| Structured reader | 1,562 | 78.65% | 37 / 68 | 150 | 248 | 42 | 719 | 403 | 0.371587639 |
| Lexical expansion | 1,575 | 79.31% | 44 / 62 | 148 | 256 | 50 | 715 | 406 | 0.322750045 |
| All four | 1,526 | 76.84% | 70 / 137 | 126 | 248 | 47 | 695 | 410 | 0.374055938 |

The structured reader received identical evidence to the library on every question. Across the 393 baseline errors, 264 remained wrong in all five trials and only three were corrected in all five. The 85% target requires 1,689 correct answers. Keep the existing library default.

Each trial covered every question index once over five batches. The 25 batches had individual caps of $0.095. The largest cost $0.075747108 and the total was $1.724275578 for 13,923 direct OpenAI Luna Flex calls including grading. OpenRouter Qwen3 embeddings came from cache. Zero-budget replays reproduced every evidence string, answer and grade. Peak evidence was 8,192 bytes for each variant. These are development results on the same ten histories used for earlier experiments.

```powershell
foreach ($v in 'pool','adaptive','reader','expand','all') {
    go run ./cmd/locomo -focus-trial "raw-next-$v" -trial-batch 0 -mode focused -kib 8 -read -openai -n 0 -budget 0
}
```

## Tool calls from past interactions

This pilot adapts [Mem2ActBench Small](https://github.com/Cantaloupe-M/Mem2ActBench/tree/c935c65be9aa19c930b60657c0c4b2b7ea13a34a/Mem2ACTBench_small). It tests one proposed tool call per request. It does not execute tools or measure multi-step success. The adapter selects 15 eligible requests per difficulty level by SHA-256 of task ID. Each history contains only the task's linked sessions, including unrelated turns and previous tool traces. Synthetic dates preserve file order. The reader sees the request, up to 8 KiB of records and five shuffled schemas (target plus four distractors by word overlap). Reference calls and grounding labels stay out of the prompt.

| Memory | Tool /60 | Exact call /60 | Numeric equivalent /60 | Exact argument values /135 |
|---|---:|---:|---:|---:|
| None | 46 | 4 | 4 | 14 |
| Raw turns | 48 | 16 | 17 | 38 |
| Episode summaries | 47 | 15 | 17 | 36 |
| Episode search returning original messages | 49 | 18 | 20 | 38 |
| Hybrid | 50 | 17 | 18 | 35 |
| Raw turns with Decisions reranking | 48 | 16 | 17 | 36 |
| Structured successful actions | 46 | 12 | 13 | 24 |
| Episode sources + structured actions | 47 | 15 | 17 | 31 |

Exact calls require the right tool and identical arguments after JSON parsing and key sorting. Numeric equivalence also accepts 101.0 for 101. Argument hits require the correct tool. Missing defaults and paraphrases can fail these checks even if the tool would accept them. For example, the episode search reader omitted 22 of 50 default-labeled arguments while choosing the right tool. The prompt asks it to omit unsupported optional fields. This is a local diagnostic, separate from official benchmark scores.

Hybrid alternates Qwen3 turn and episode results, starting with a turn, deduplicates original messages by ID and restores chronological order. It recovered two exact calls over turns and lost one on numeric formatting. Episode search recovered three and lost the same one. On act-42 it recovered player 9527 while turns and hybrid picked 245.

Decisions scored up to 32 top turns in one request per history with a roughly 32 KiB candidate limit and one relevance predicate per turn. Stable probability sorting preserved tied ranks and the remaining vector results. It changed 20 reader contexts and no exact-call outcomes. Scoring alone accounted for $0.04697 over 60 tasks. Keep the extra pass disabled by default.

Structured memory uses one Table row per historical call with a matching call ID and tool name and an explicit success result. Each row contains the preceding user request, tool name, arguments and result. The adapter emitted 957 rows across the sampled histories, including 42 with string arguments preserved as supplied. Three tasks had no eligible actions and received empty contexts. Whole records ranked by Qwen3 averaged 5,354 bytes per task after packing.

Allowing equivalent numbers, structured memory gained one call over episode sources and lost eight. Five of those losses involved a reference value present in the episode context but absent from the entire structured history. In act-42 the user supplied player ID 9527 in conversation. The structured reader recovered the season and tournament but selected player 203. Historical successes alone leave gaps in what the agent can recall.

Combined retrieval alternates episode sources and successful actions, starting with an episode. Each action shares its tool result's ID and timestamp. The first representation that fits wins for that ID. The reader saw an average of 7,675 bytes, with action records in 49 of 60 contexts. Allowing equivalent numbers, combined retrieval gained no calls over episode sources and lost three (act-03, act-29 and act-42). It lost one against hybrid (act-03). In act-42 both contexts contained player 9527, but the combined reader picked 245. The pilot cannot distinguish context effects from reader variation.

Direct OpenAI GPT-6 Luna handled all generation and Decisions. OpenRouter supplied only Qwen3 Embedding 8B. The original six modes accounted for about $0.309 including retained reservations. Structured preparation added $0.00155 and prediction added $0.02062 with cached queries and baselines. Combined preparation used cached embeddings and episodes. Prediction added $0.01794. The largest invocation across all eight modes accounted for $0.04611 rounded up. Cached work is free on replay. These are estimates at configured rates.

Run from the repository root in PowerShell. Use zero budget for cached replay. For a fresh run set the per-invocation budget to 0.095 and split episode preparation into groups of ten with `-only act-00,act-01,...` before preparing sources or hybrid.

```powershell
python cmd/locomo/actions.py
foreach ($mode in "none","turns","episodes","sources","hybrid","rerank","structured","combined") {
    foreach ($phase in "-prepare","-read") {
        if ($mode -eq "none" -and $phase -eq "-prepare") { continue }
        go run ./cmd/locomo -dataset actions -openai -n 0 -budget 0 -mode $mode -kib 8 $phase
        if ($LASTEXITCODE) { throw "$mode $phase failed" }
    }
}
python cmd/locomo/actions.py 8
```

## Controlled representation comparison

All runs use the same standalone Luna judge and 1,986 text-only questions. The three original methods share the attribution-aware reader. Later experiments describe reader changes below. Each method takes whole items in Qwen3 relevance order, skips items that do not fit, then presents the selected evidence chronologically. The budget includes dates and speaker labels. Original messages reserve one date per message and print it once per day. The raw-turn baseline indexes each message independently in Table. The two episode baselines search the same episode vectors and return either the summary or the original messages belonging to each selected episode.

| Representation | 4 KiB | 8 KiB | 16 KiB | 36 KiB |
|---|---:|---:|---:|---:|
| Episode summaries | 70.64% | 74.22% | 76.08% | 76.94% |
| Source messages via episodes | 68.28% | 73.92% | 78.95% | 81.12% |
| Independently indexed turns | 69.44% | 73.16% | 77.29% | 80.82% |
| Hybrid turns + episode sources | — | 76.49% | 78.80% | — |
| Message-level rank fusion | — | 77.59% | — | — |
| Fusion with evidence notes | — | 78.20% | — | — |
| Contextual embeddings with fusion and evidence notes | — | 77.95% | — | — |
| Fusion with compact facts and evidence notes | — | 78.10% | — | — |
| Focused retrieval with revised reader | — | **80.92%** | — | — |

### Focused retrieval at 8 KiB

The benchmark runner reached **1,607/1,986** on the full text-only set and 1,204/1,540 (78.18%) excluding adversarial questions. This is a development result after repeated experiments on the same benchmark. This historical baseline is available as `-focus-trial control`.

1. Luna reads dated pages of up to 20 messages without questions or labels. It returns compact first-person facts keyed to the speaker's original turn. There were 4,046 nonempty records across 5,882 messages and 399 pages. Original messages and episodes still determine the Table rankings.
2. The `distilled` control replaces each ranked turn with its compact fact, skipping empty entries. With the previous notes reader it scored 1,551/1,986, two below fusion with notes.
3. The `focused` variant keeps the first 16 fused hits verbatim. Later hits use compact facts from speakers named in the question, or all speakers when none match. It charges the exact UTF-8 byte cost including speaker labels and one header per date. Evidence averaged 8,181 bytes and peaked at 8,192. Instructions, the question and generated output are outside the evidence budget, as in the baseline.
4. The revised reader collects evidence notes, separates event dates from mention dates, combines examples across dates and allows qualified inferences. The same standalone judge evaluates only the answer. Both packing and instructions changed, so the result measures their combined effect.

Compared with fusion with notes, focused retrieval gained 109 answers and lost 55 (+2.72 percentage points, paired conversation bootstrap interval +1.57 to +4.07). It improved on nine conversations. Net changes were +30 single-hop, +19 multi-hop, +6 temporal, +7 open-domain and −8 adversarial. The interval covers conversation sampling only.

The focused runner creates fresh single-table banks through memo.Open and Record in both preparation and reading. Preparation calls Bank.Context to rank both row types with one VECTOR8 search, reading calls Bank.Answer and grading still uses the original standalone judge. Provider inputs use the existing cache, including the original Qwen3 batches. A zero-budget replay reproduced all 10 context files, 10 answer files and the scores file byte-for-byte. This verifies the implementation against the original run without testing fresh model variability.

Both experiments replayed byte-for-byte from cache. Direct OpenAI GPT-6 Luna handled fact extraction, reading and grading. The only OpenRouter model was Qwen3 Embedding 8B, with cached vectors. The runner accounted for $0.169 for shared fact preparation, $0.634 for the compact control and $0.654 for focused reading and grading. The largest invocation accounted for $0.06319 rounded up against a $0.095 cap. These estimates exclude prior cache generation.

### Offline evidence check at 8 KiB

A temporary instrumented build reproduced all 1,986 saved contexts and tracked message IDs during packing. Of 1,540 standard questions, 1,527 had nonempty evidence labels that mapped entirely to stored messages. Among 332 incorrect answers in that subset, 225 included all labeled IDs and 158 included all of them verbatim. For temporal errors those counts were 60 and 47 out of 71. A compact fact can omit the detail a question needs, and evidence labels can be incomplete.

A local experiment added a lexical rank to the two vector ranks. It used ideas from [Memori's hybrid retrieval](https://github.com/MemoriLabs/Memori/blob/main/core/src/lib.rs) and [Mem0's scoring code](https://github.com/mem0ai/mem0/blob/main/mem0/utils/scoring.py). Each document concatenated the speaker, original message and compact fact. Lowercase and split on non-letter, non-number characters. Score each query token with BM25 over the conversation, using k1 = 1.2, b = 0.75 and IDF = ln((N + 1) / (df + 0.5)). Add 0.35 / (60 + one-based lexical rank) for positive matches. Ties preserve the previous ranking. Keep the same 16 verbatim slots, speaker rule and 8 KiB limit. Labels were used only for measurement.

| Standard questions with all labeled IDs | Default | With BM25 |
|---|---:|---:|
| Anywhere in evidence | 1,351 / 1,527 | 1,381 / 1,527 |
| Verbatim | 1,067 / 1,527 | 1,133 / 1,527 |
| Temporal, anywhere | 299 / 320 | 306 / 320 |
| Multi-hop, anywhere | 190 / 278 | 197 / 278 |

BM25 gained 35 and lost 5 fully covered questions. The experiment used cached vectors and facts at zero API cost. Answer accuracy, CPU cost and latency for this variant remain unmeasured. The historical control uses the two vector ranks.

### Paired reader trials at 8 KiB

These are answer scores for 18 distinct questions per conversation from all ten LoCoMo histories. The runner uses the existing deterministic selection, the same standalone Luna grader for each answer, and the same 8,192-byte evidence limit including headers. The 140 standard and 40 adversarial questions below form a development sample. Every control verdict matched its corresponding full-run verdict.

| Variant | Overall /180 | Standard /140 | Adversarial /40 | Gains | Losses | Run accounting |
|---|---:|---:|---:|---:|---:|---:|
| Control | 143 (79.44%) | 106 | 37 | 0 | 0 | $0.00000 |
| Lexical + shorter representation | 144 (80.00%) | 108 | 36 | 6 | 5 | $0.06758 |
| Weekdays + calendar instructions | 145 (80.56%) | 108 | 37 | 4 | 2 | $0.07718 |
| Both | 145 (80.56%) | 107 | 38 | 4 | 2 | $0.09592 |
| Both + multi-hop instructions | 145 (80.56%) | 107 | 38 | 5 | 3 | $0.07670 |

The lexical trials use the BM25 fusion above, then take the shorter of an eligible fact and its original after the first 16 hits. The date trials add weekday labels and ask the reader to resolve relative dates against the local header. Multi-hop instructions ask it to connect references across dates and check list completeness. The date-only trial improved temporal answers from 24 to 26 of 32. Multi-hop accuracy went from 15/23 in the control to 14/23 with the extra instructions.

The initial 20-question-per-history runs scored 159/200 (control), 161/200 (lexical), 162/200 (dates) and 162/200 (multi-hop). The combined run stopped at the budget guard with outstanding request reservations. To keep the total for that variant below $0.10, we reduced every history to the first 18 selected questions and resumed serially. Costs above include all initial calls, cache reuse and outstanding reservations, plus the combined retry ($0.091964602 + $0.003950600). Luna calls went directly to OpenAI. All OpenRouter Qwen3 embeddings were cached.

All five missed 28 of the same questions. Of those, 18 had at least one labeled source with a dataset image caption, compared with 48 of the remaining 152. Text-only ingestion omits these captions. This association motivates testing caption inclusion separately with the same byte limit. It does not show that all 18 answers depend on images.

Replay with cached inputs from the repo root. Each nonzero budget applies to one variant including reading and grading.

```powershell
foreach ($v in 'control','lexical','dates','both','multihop') {
    go run ./cmd/locomo -mode focused -kib 8 -read -openai -n 0 -focus-trial $v -limit 18 -budget 0
}
```

### Caption, fact-vector and speaker-profile trials at 8 KiB

These three benchmark-only changes reuse the 18 questions per conversation, 16 verbatim slots, baseline reader, and standalone Luna judge from the paired trials. Each variant starts with the same cached episodes, message vectors and compact facts. The runner enriches its temporary Table bank before answering any questions. It reads no question labels or reference answers to build the additional index.

- **Captions** appends the supplied LoCoMo `blip_caption` to each corresponding message and its compact fact. Qwen3 re-embeds the augmented message. The original episode summaries stay fixed. A caption counts toward the 8 KiB evidence limit. This condition has access to extra dataset information and uses no vision model.
- **Fact vectors** embeds each nonempty compact fact with its speaker. The independent fact ranking contributes a third reciprocal rank for the corresponding message.
- **Speaker profiles** asks Luna once per history to group recurring topics across sessions, with up to six topics per speaker. Qwen3 embeds each speaker and topic summary. The third ranking assigns each linked message the midpoint rank of its topic. Out-of-range citations, duplicates and citations to another speaker are discarded. The reader sees the linked messages and facts, keeping generated profiles out of its evidence.

| Variant | Overall /180 | Standard /140 | Adversarial /40 | Gains | Losses | Accounted USD |
|---|---:|---:|---:|---:|---:|---:|
| Control | 143 (79.44%) | 106 | 37 | 0 | 0 | $0.00000 |
| 1,226 captioned messages | 143 (79.44%) | 105 | 38 | 5 | 5 | $0.06021 |
| 4,046 independent fact vectors | 142 (78.89%) | 107 | 35 | 5 | 6 | $0.06127 |
| 117 speaker topics | 138 (76.67%) | 101 | 37 | 4 | 9 | $0.09015 |

Gains and losses are paired against the control. Captions corrected both questions about purple hair but tied the control at 44/66 on questions with at least one captioned source. Fact vectors improved open-domain answers from 4 to 6 of 12 but lost two adversarial answers. No variant improved multi-hop accuracy. All four approaches missed 28 common questions, leaving even a perfect choice among their saved answers at 152/180. The 90% target requires 162 correct.

The runner used direct OpenAI GPT-6 Luna and OpenRouter only for Qwen3 embeddings. Costs include incremental indexing, reader and judge requests. The first profile attempt returned incomplete JSON. Accounting includes its $0.008267700 charge and outstanding reservations, plus $0.081878921 for the shorter successful trial. Replaying from cache reproduced all 30 new score files byte for byte. The comparison uses a development sample and excludes earlier shared cache generation.

To replay with the same question selection and no API spending, run from the repository root with the cached responses and embeddings.

```powershell
foreach ($v in 'control','captions','factvectors','entities') {
    go run ./cmd/locomo -mode focused -kib 8 -read -openai -n 0 -focus-trial $v -limit 18 -budget 0
}
```

### Diagnosing the 28 shared misses

The control, captions, fact-vector and speaker-profile trials all missed the same 28 questions on the 180-question sample. The runner reconstructs the intersection from their saved verdicts. In each of the nine affected histories it also takes the first equally many unanimous successes in the fixed selection order. These 28 controls check for regressions. They are easier than the misses and are matched by conversation only. This deliberately selected set cannot estimate full LoCoMo accuracy.

The 28 questions cite 74 source IDs. The 73 valid references have a median length of 32 words and a maximum of 59. Six references have 50 or more words. The diagnostic skips missing ID D10:19 in conv-42 question 58 and malformed ID D:11:26 in conv-43 control 18. All methods use the original single-answer judge without corrections. Question indices are zero-based.

We compared evidence units inspired by [Dense X Retrieval](https://aclanthology.org/2024.emnlp-main.845/) and separated search from evidence presentation as in [MemLoc](https://arxiv.org/abs/2609.07093). These are small experiments, not reproductions. The original 8 KiB reader sees text only. For the retrieval comparisons, Qwen3 embeds speaker-prefixed units. The benchmark ranks them by exact cosine similarity and renders the selected records in chronological order. This isolates the retrieval unit from Memo's episode fusion, fact compression and VECTOR8 quantization.

- `turns` retrieves complete messages. `compact` limits this to twelve hits.
- `sentences` splits on punctuation before whitespace. `semantic` joins adjacent sentences in the same turn when their cosine similarity exceeds the history's median within-turn similarity. The vector of a joined chunk is the sum of its sentence vectors.
- `parent` ranks sentences, then displays the complete source message once, at its best sentence rank. `probes` adds three Luna-generated searches to the original question, combines sentence ranks with reciprocal rank fusion and returns parent messages.
- `reader` changes only the reading instructions on stored baseline evidence. `localize` instead asks Luna to select numbered source lines, retains their original wording and dates and uses the original reader. Both evidence passes are individually limited to 8 KiB.
- `oracle` uses valid human evidence labels to select messages. It is diagnostic only. Annotations may be incomplete and unrelated context may still help.

| Trial | Recovered /28 | Controls retained /28 | Incremental USD |
|---|---:|---:|---:|
| Semantic chunks | 5 | 28 | $0.02083 |
| Whole messages | 4 | 27 | $0.02112 |
| Individual sentences | 3 | 27 | $0.02533 |
| Three query probes + parent | 3 | 26 | $0.02733 |
| Sentence search + parent | 2 | 27 | $0.02027 |
| Alternative reader | 2 | 27 | $0.02037 |
| Line selection | 1 | 27 | $0.02555 |
| Top twelve messages | 0 | 24 | $0.00996 |
| Labeled evidence, diagnostic only | 11 | 24 | $0.00778 |

**Validation.** On the remaining 124 questions, semantic chunks scored 107/124 against 115/124 for the existing library. They gained three answers and lost eleven. Across all 180 questions, semantic retrieval scored **140/180 (77.78%)** against **143/180 (79.44%)**. The validation run cost $0.04078. The complete diagnostic series including validation accounted for $0.21933, below $0.10 for each run. A final zero-budget replay reproduced all counts.

Across eight methods without label access, ten different misses received at least one passing answer, but none of the eight multi-hop misses did. This union uses hindsight and is not a runnable selection strategy. Keep the existing retrieval path. A useful next comparison would add semantic matches alongside message and episode ranks and test whether list questions benefit from retrieving distinct supporting examples.

Semantic grouping reduced 15,781 sentences to 10,629 chunks across the nine histories. It recovered conv-41/64, conv-43/56, conv-43/70, conv-48/223 and conv-49/149. The first three cover a likely career, a start month inferred from a duration and a list of travel destinations. The judge accepted a qualified answer to the fourth, which contains an unsupported premise, and the last concerns advice about diet and exercise. These are judge verdicts. For example, in conv-30/21, the judge rejected the baseline and accepted nearly identical wording from whole-message retrieval about a book being read by May 27.

Costs are incremental, including direct OpenAI Luna and OpenRouter Qwen3 embedding calls. The sentence trial paid for the shared sentence index. Overlapping initial runs populated some of the same Qwen cache keys. Five outputs in conv-50 changed when replaying sentences and probes against the final cache, with identical verdicts. Costs include the extra calls to cache these responses. Run trials sequentially to avoid overlapping cache writes.

<details>
<summary>Which of the 28 questions changed?</summary>

Yes in the final column means the original reader passed with labeled evidence. Each row records the standalone judge verdicts. The method names match the runner flags.

| History / index | Question | Methods that passed without labels | With labels |
|---|---|---|---|
| conv-30 / 21 | When did Jon start reading "The Lean Startup"? | turns, reader | No |
| conv-30 / 57 | What advice does Gina give to Jon about running a successful business? | probes | No |
| conv-41 / 64 | What job might Maria pursue in the future? | semantic | Yes |
| conv-42 / 14 | What nickname does Nate use for Joanna? | sentences | Yes |
| conv-42 / 58 | What things has Nate reccomended to Joanna? | — | No |
| conv-42 / 81 | What recipes has Joanna made? | — | No |
| conv-42 / 167 | What does Joanna recommend to make a living room comfy like hers? | localize | Yes |
| conv-43 / 2 | What items does John collect? | — | No |
| conv-43 / 4 | What books has Tim read? | — | No |
| conv-43 / 20 | Which city was John in before traveling to Chicago? | turns, reader | No |
| conv-43 / 56 | When did Tim start playing the violin? | semantic, sentences | Yes |
| conv-43 / 61 | What books has John read? | — | Yes |
| conv-43 / 70 | Which Star Wars-related locations would Tim enjoy during his visit to Ireland? | semantic, turns, parent | Yes |
| conv-44 / 19 | What is an indoor activity that Andrew would enjoy doing while make his dog happy? | — | Yes |
| conv-44 / 33 | What can Andrew potentially do to improve his stress and accomodate his living situation with his dogs? | — | No |
| conv-47 / 6 | Does James live in Connecticut? | — | No |
| conv-47 / 37 | When did John spend time with his sister and dogs? | — | No |
| conv-48 / 88 | What activities does Deborah pursue besides practicing and teaching yoga? | — | Yes |
| conv-48 / 123 | What did Jolene and Anna discuss while watching the sunset by the sea? | — | No |
| conv-48 / 179 | What did Jolene recently play that she described to Deb? | — | No |
| conv-48 / 223 | What kind of event did Deborah present at recently? | semantic, probes | Yes |
| conv-49 / 36 | What kind of foods or recipes has Sam recommended to Evan? | — | No |
| conv-49 / 80 | When did Evan have a drunken night with his friends? | — | No |
| conv-49 / 106 | What did Evan start painting years ago due to being inspired by a friend's gift? | — | No |
| conv-49 / 149 | What advice did Evan suggest Sam seek from a doctor? | semantic, turns, sentences, parent, probes | No |
| conv-50 / 18 | How many times has Calvin had to deal with insurance paperwork? | — | Yes |
| conv-50 / 136 | When did Dave sell the car he restored last year? | — | No |
| conv-50 / 200 | What new item did Calvin buy recently? | — | Yes |

</details>

**Reference audit.** In conv-30 question 57, Jon gives Gina the advice the question attributes to Gina. In conv-47 question 37, James describes his sister and dogs, while the question asks about John. In conv-48 questions 123 and 179, Deborah describes the sunset and card game, while the questions name Jolene. In conv-49 question 80, the source says yesterday on January 10, 2024, while the reference uses January 9, 2023. These examples stay in the denominator.

Replay from the repository root with all four sets of 18-question scores, the saved 8 KiB contexts and the response caches available. Each result file in `.locomo/qa/challenge-*.json` includes the history, question index, answer, verdict, evidence size and control flag. The validation file uses the remaining 124 questions, outside both selected groups.

```powershell
foreach ($v in 'turns','compact','sentences','semantic','parent','probes','reader','localize','oracle','validation') {
    go run ./cmd/locomo -challenge $v -mode focused -kib 8 -read -openai -n 0 -budget 0
}
```

### Relationship retrieval at 8 KiB

This trial reuses the 18 fixed questions per history and the original control reader and judge. The relationship index is built before question answering, entirely from the speaker's cached facts. No reference answers, question categories or evidence labels enter extraction or ranking.

1. Give Luna each speaker's dated facts with local source numbers. Ask for up to ten predicates with compact object lists, each object linked to a source. Reject references outside the speaker's list. The groups are model summaries and can omit or misclassify objects.
2. Embed each speaker, predicate and object list together using Qwen3. Store the vector, rendered group and referenced messages in a temporary `rel:` row in the existing Table. Message and episode ranks exclude these rows.
3. For questions starting with what, which, where, who, how many, list or name, take the two nearest relationship groups whose speaker appears in the question. Reserve at most 1,536 bytes for complete group lines. Pack the usual message and episode evidence into the remaining bytes. All other questions use the original path.

Reproduce from the repo root with cached data. The runner writes a `.scores` file and a `.trace` file containing evidence and answers per conversation under `.locomo/qa/trial-relations-18-*`.

```powershell
go run ./cmd/locomo -mode focused -kib 8 -read -openai -n 0 -focus-trial relations -limit 18 -budget 0
```

The relationship trial indexed 189 groups. The groups linked 793 distinct messages from 4,046 available compact facts. Of the eight multi-hop misses, all eight triggered retrieval. Of their 42 labeled source references, 41 were valid, 40 had a compact fact, 14 appeared in the relationship index and 10 were linked by a displayed group. These counts describe the relationship rows alone. The regular message evidence remained available. The two gains were a single-hop question (conv-26/135) and an adversarial question (conv-50/188).

### Evidence selection and aggregation at 8 KiB

In the full 1,986-question baseline, 110 of 282 multi-hop answers were incorrect. Of those 110, 54 lacked at least one labeled message in the packed context, 32 had all labeled messages with at least one compressed, 22 had all labeled messages verbatim and two had invalid labels. These are coverage diagnostics. They cannot establish whether compression removed a necessary detail or whether the labeled sources alone suffice to answer the question.

Each experiment below starts from the same control. To reproduce it, substitute the trial name in the command above. All runs use the same 180 question IDs and grader, direct OpenAI GPT-6 Luna and OpenRouter Qwen3 Embedding 8B. The evidence cap is 8,192 bytes for the final reader. Costs are incremental with the existing cache, including new indexing, generation, embeddings and grades. They exclude prior cache creation. Relationship cost includes $0.008540400 for an interrupted extraction attempt and $0.082891717 for completion.

- `diversify` selects the 16 verbatim messages from the top 64. Starting with the strongest result, subtract 0.30 times maximum cosine similarity to selected messages and 0.15 per previous selection from the same episode (up to two) from normalized relevance. Preserve the remaining order for facts.
- `aggregate` keeps the control context. On 58 questions with count, list, comparison or plural wording, ask Luna to enumerate items with speaker-line references before answering in the same call, separating subjects and dates and merging duplicate events. Only the answer is graded. References are model-generated and unchecked.
- `second` uses the same question openings as relationships. Give Luna up to 1,400 bytes from the top ten messages in an extra call. If it suggests a new query, embed it and add a reciprocal-rank vote with weight 0.55 for its first 16 messages, by source ID. Repack once.
- `atomic` selects 32 messages per history by word count plus four points per sentence, comma and occurrence of “ and ”. Ask Luna for two or three independent facts per selected message in batches of 16. Store them as temporary `atom:` rows in the same Table. Give the first 16 distinct parents a reciprocal-rank vote with weight 0.45, once per parent. The reader sees the original messages or baseline facts.

| Trial | Correct | Accuracy | Multi-hop /23 | Gains / losses vs control | Fixed /28 shared misses | Accounted USD |
|---|---:|---:|---:|---:|---:|---:|
| Control | 143 | 79.44% | 15 | — | 0 | 0 (cached) |
| Relationships | 145 | 80.56% | 15 | 2 / 0 | 0 | 0.091432117 |
| Diversity | 142 | 78.89% | 14 | 4 / 5 | 1 | 0.058716315 |
| Aggregation | 141 | 78.33% | 15 | 1 / 3 | 0 | 0.097317508 |
| Second search | 142 | 78.89% | 14 | 0 / 1 | 0 | 0.040814864 |
| Atomic facts | 143 | 79.44% | 15 | 5 / 5 | 2 | 0.083092205 |

The always-on aggregation attempt stopped at the budget guard with 24 reader responses missing. The table reports the narrower question-based version, reusing cached answers. The total includes the interrupted attempt ($0.092697108), the gated run ($0.004141500) and one final response ($0.000478900) with a reduced output ceiling of 3,072 tokens. All six sets of scores replayed identically at zero additional spend.

The second search changed 73 contexts. Atomic indexing added 804 rows. Of the 28 misses shared by control, captions, fact vectors and entity profiles, diversity recovered conv-42/167 and atomic indexing recovered conv-30/21 and conv-30/57. Neither fixed any of the eight multi-hop misses, and neither did any other trial. Matching dated speaker lines against raw messages and cached facts found 29 of the 41 valid references in each variant's message evidence, covering all valid references on only three of the eight questions. This excludes relationship prefixes.

Some reference answers depend on information outside the transcript. For example, conv-43/2 expects fantasy movie DVDs. In D27:20 John asks about favorite fantasy movies and says “These are mine.” The image caption describes a collection of Star Wars movies. Only the image search metadata explicitly mentions DVDs, and it is excluded from retrieval. Keep the control for now. A two-question gain on this development slice gives little evidence of a general improvement.

### Oracle evidence on all 110 multi-hop failures

The 8 KiB focused baseline answered 172 of 282 multi-hop questions correctly. The runner matched the saved grades against conversation ID, question index and category, then selected the 110 misses. It passed only the valid labeled messages verbatim in chronological order with dates and speakers to the same Luna reader. The reference answer was available only to the usual single-answer grader. Two cases had one nonexistent ID each (conv-42/58 D10:19 and conv-47/38 D4:36). Both ran with the remaining messages. The largest evidence set was 1,877 bytes.

| Baseline evidence | Recovered | Rate |
|---|---:|---:|
| Missing a labeled message | 22/54 | 40.7% |
| All present, some compressed | 8/32 | 25.0% |
| All verbatim | 3/22 | 13.6% |
| Incomplete labels | 1/2 | 50.0% |
| Total | 34/110 | 30.9% |

Among the eight misses on the 180-question slice, the oracle recovered John's books, Deborah's activities and Calvin's insurance count. The remaining five include John's collection, where the transcript omits the DVD detail. Removing distractors, restoring verbatim text and adding missing messages all change the reader input. The 76 remaining errors may also reflect missing context, visual details, annotation gaps or grading. This failure-only test cannot measure regressions or establish an accuracy ceiling.

The run used 186 new direct OpenAI GPT-6 Luna calls including grading, reused cached responses and cost $0.019239804 against a $0.095 cap. No embedding calls were made. A zero-budget replay reproduced `.locomo/qa/challenge-oracle-multihop.json` byte for byte.

```powershell
go run ./cmd/locomo -challenge oracle-multihop -mode focused -kib 8 -read -openai -n 0 -budget 0
```

### Follow-up on the 76 oracle failures

Each trial uses the same 76 rejected answers from `challenge-oracle-multihop.json` to select questions. The runner verifies the ordered question IDs against the 110 baseline misses. All calls used direct OpenAI. Terra used [Flex processing](https://developers.openai.com/api/docs/guides/flex-processing/) at [short-context rates](https://developers.openai.com/api/docs/pricing/) with low reasoning effort and a 1,536-token completion limit. Costs include uncached grading calls.

| Trial | Change | Result | Accounted USD |
|---|---|---:|---:|
| adjacent | Luna reads each valid labeled turn plus one turn on either side in the same session, deduplicated in order | 9/76 recovered | 0.016535203 |
| terra | GPT-6.1 Terra reads the identical oracle prompt and evidence | 14/76 recovered | 0.039128707 |
| audit | Terra independently grades the unchanged Luna answers against the reference, with a brief reason and no prior verdict | 0/76 overturned | 0.013932003 |

The first two use the original Luna judge. Their largest contexts were 4,640 and 1,877 bytes respectively. Four recoveries overlap. Five were unique to adjacent turns and ten to Terra. This leaves 57 questions that neither recovered, including all five unresolved multi-hop questions from the 180-question slice. The union of 19 is a diagnostic count across two trials. No combined method was tested and no prior successes were retested.

In conv-26/61, the preceding turn asks for the band's name, clarifying that “Summer Sounds” names a band. The audit checks agreement with the reference, which can itself be incomplete or depend on missing media. All three result files under `.locomo/qa/challenge-*.json` replayed byte for byte without spending.

```powershell
foreach ($v in 'adjacent','terra','audit') {
    go run ./cmd/locomo -challenge $v -mode focused -kib 8 -read -openai -n 0 -budget 0
}
```

### One consolidated memory per history

This experiment tests the storage cost of replacing the full history with a single evolving memory capped at 8,192 UTF-8 bytes. The control uses the original 18 questions per conversation across ten histories. Both methods use the same reader instructions, single-answer judge and question IDs. The maximum reader evidence size is 8 KiB in either case.

1. Reuse the 4,046 nonempty Luna facts extracted from 5,882 messages. Sort by time and split each history into two equal batches, rounding the first up. The consolidation prompts never see questions or reference answers.
2. Ask Luna for a dated, speaker-attributed draft from the first batch. Rewrite that draft with the second batch, without access to the first batch's source facts. Ask for up to 40 short lines. If a response exceeds 8 KiB, ask once for a shorter version and reject it if still oversized. Never cut the timeline at the byte boundary.
3. Stage the draft in memory and commit only the final text and its Qwen3 Embedding 8B vector to a separate, empty Table per history. Verify the committed text before reading. There are no verbatim source rows, original facts or episode rows in this store. With only one row per history, the query vector cannot change which evidence is returned.
4. Measure bytes across all objects in each isolated mock S3 store after durable writes, before closing. These figures include Table metadata and write history. They are specific to this benchmark's batching and storage layout. They exclude the runner's local caches. Count live VECTOR8 rows, excluding query embeddings.

| Measure | Focused baseline | Consolidated |
|---|---:|---:|
| Accuracy | 143/180 (79.44%) | 108/180 (60.00%) |
| Single-hop | 63/73 | 39/73 |
| Temporal | 24/32 | 15/32 |
| Multi-hop | 15/23 | 12/23 |
| Open-domain | 4/12 | 5/12 |
| Adversarial | 37/40 | 37/40 |
| Stored vectors | 6,803 | 10 |
| Store bytes in scored run | 30,827,500 | 92,378 |
| Store bytes in zero-budget replay | 34,688,063 | 109,865 |
| Mean reader evidence bytes | 8,180.6 | 6,422.5 |

Consolidation fixed three answers and lost 38, with fewer correct answers in all ten histories. The largest drop was single-hop recall. For example, conv-42/105 lost the description of Nate's chocolate and vanilla swirl ice cream. This comparison tests one summary per conversation. Multiple topic summaries and repeated long-term updates remain untested.

The baseline replay cost $0. The experiment used direct OpenAI GPT-6 Luna on Flex and OpenRouter only for Qwen3 embeddings. The initial attempt ($0.023400928) produced oversized summaries and two reader traces matching the first draft, then stopped on incomplete JSON. Its scores were discarded. A second attempt ($0.013200450) hit another incomplete JSON response. The successful invocation ($0.040117297) reused valid cached work and lowered reasoning effort for uncached rewrites, keeping reader and grading settings unchanged. Total incremental accounting was $0.076718675 including reservations for failed requests, excluding existing cache creation. The final set used 20 initial and update prompts plus four shortening prompts. All 180 inputs matched the corresponding final summaries (4,926–7,385 bytes). They included dates from both halves in all ten histories. Scores replayed identically with zero budget.

```powershell
foreach ($v in 'control','consolidated') {
    go run ./cmd/locomo -focus-trial $v -limit 18 -mode focused -kib 8 -read -openai -n 0 -budget 0
}
```

### Consolidated memory per episode

This benchmark keeps the existing episode boundaries and uses the same 18 questions per history, Luna reader, single-answer grader and 8,192-byte cap as the focused control. It isolates a compact Table from the original store.

1. For each episode, use its date, cue and nonempty speaker-attributed facts. Fall back to the original episode narrative when there are no facts. No questions, labels or raw turns enter the rewrite prompt.
2. Direct OpenAI GPT-6 Luna on Flex rewrites batches of up to 12 episodes at low reasoning effort. Embed each resulting text with Qwen3 Embedding 8B via OpenRouter. Store only the start time, rewritten text and one VECTOR8 per episode.
3. Search by the same question vector. Take whole episodes in similarity order while they fit, including date labels in the byte count. Restore chronological order before reading. Use the original Luna reader and grader settings.
4. Count live memory vectors, excluding query vectors. Measure the total bytes of durable objects in separate mock S3 stores before closing. The measurement includes Table metadata and write history, so the byte totals can vary on replay. Neither store includes local benchmark caches.

| Measure | Focused baseline | Per episode |
|---|---:|---:|
| Accuracy | 143/180 (79.44%) | 119/180 (66.11%) |
| Single-hop | 63/73 | 51/73 |
| Temporal | 24/32 | 21/32 |
| Multi-hop | 15/23 | 6/23 |
| Open-domain | 4/12 | 5/12 |
| Adversarial | 37/40 | 36/40 |
| Stored vectors | 6,803 | 921 |
| Store bytes in scored run | 30,826,958 | 4,219,949 |
| Store bytes on replay | 34,688,012 | 4,533,180 |
| Mean reader evidence bytes | 8,180.6 | 8,160.7 |

Episode consolidation gained three answers and lost 27. It scored below control in nine of ten histories and recovered none of the eight targeted multi-hop misses. Compared with a single rolling memory per history, it improved overall accuracy by 11 answers but dropped from 12 to six multi-hop answers. Readers saw 22.7 episodes on average. For conv-30/29 the rewrite preserved Jon's Rome trip, but the selected episodes supported only Paris for Jon. The reader missed Rome.

The scored run used 351 new Luna calls and 34 Qwen3 embedding batches. Incremental cost including rewriting, embeddings, reading and grading was $0.055334133 against a $0.095 cap. Cached baseline ingestion, facts, question vectors and prior grades were reused. Both trials replayed with identical scores and no additional spend. The per-episode replay also matched the saved evidence and answer traces.

```powershell
foreach ($v in 'control','episode-memory') {
    go run ./cmd/locomo -focus-trial $v -limit 18 -mode focused -kib 8 -read -openai -n 0 -budget 0
}
```

### Fact-only memory at 8 KiB

Use one row per nonempty fact from the baseline's Luna extraction. Each row stores a timestamp, speaker-prefixed fact and Qwen3 Embedding 8B vector in VECTOR8. A fact is one compact description per source turn and may include several details. There is no further splitting or consolidation.

The runner reconstructs the control from cache for measurement. Only the isolated fact Table is searched. It contains no original message rows, episode narratives or source lists. Rank by question-vector similarity, keep whole facts that fit, then restore chronological order with a shared date header per day. Use the same 180 questions, reader and single-answer grader. The budget includes date headers, speaker labels and newlines.

| Measure | Baseline | Fact only |
|---|---:|---:|
| Accuracy | 143/180 (79.44%) | 131/180 (72.78%) |
| Single-hop | 63/73 | 54/73 |
| Temporal | 24/32 | 22/32 |
| Multi-hop | 15/23 | 14/23 |
| Open-domain | 4/12 | 5/12 |
| Adversarial | 37/40 | 36/40 |
| Stored vectors | 6,803 | 4,046 |
| Store bytes in scored run | 30,818,562 | 18,003,550 |
| Store bytes on replay | 33,754,136 | 18,565,000 |
| Mean evidence bytes | 8,180.6 | 8,183.0 |

The fact-only run gained two answers and lost 14, including nine single-hop losses. It recovered none of the eight targeted multi-hop misses. It scored lower in eight histories and tied in two. Storage fell 41.6% in the scored run, measured across durable objects in isolated mock S3 stores. Total bytes include Table metadata and write history, which can vary on replay. The vector count fell 40.5%, excluding query vectors.

All 16,012 displayed fact lines matched their cached dated facts. Direct OpenAI GPT-6 Luna on Flex made 254 new calls for reading and grading, costing $0.029686657 against a $0.095 cap. The baseline, fact extraction and OpenRouter Qwen3 vectors were cached. These costs exclude prior cache creation. The fact-only scores and evidence traces replayed byte for byte at zero spend.

```powershell
foreach ($v in 'control','fact-only') {
    go run ./cmd/locomo -focus-trial $v -limit 18 -mode focused -kib 8 -read -openai -n 0 -budget 0
}
```

### Raw messages only at 8 KiB

The `raw-only` trial indexes every original speaker-prefixed message directly from the transcript, including replies without a compact fact. It skips fact extraction and episode generation. Each row stores the timestamp, original speaker and text, and one Qwen3 Embedding 8B vector in VECTOR8. Fact-only uses the same Table schema, ranking and packing code. Both take whole results in vector similarity order, restore chronological order and share a date header per day. The reader budget of 8,192 bytes includes formatting. All three trials use the same 180 question IDs and unchanged Luna reader and judge.

| Measure | Focused baseline | Fact only | Raw only |
|---|---:|---:|---:|
| Accuracy | 143/180 (79.44%) | 131/180 (72.78%) | 134/180 (74.44%) |
| Single-hop | 63/73 | 54/73 | 61/73 |
| Temporal | 24/32 | 22/32 | 21/32 |
| Multi-hop | 15/23 | 14/23 | 13/23 |
| Open-domain | 4/12 | 5/12 | 3/12 |
| Adversarial | 37/40 | 36/40 | 36/40 |
| Stored vectors | 6,803 | 4,046 | 5,882 |
| Store bytes on offline replay | 33,757,235 | 18,534,714 | 27,158,724 |

Raw-only gained five answers and lost 14 against the baseline. Against facts it gained 14 and lost 11. It recovered none of the eight targeted multi-hop misses. All 12,627 displayed messages matched dated, speaker-attributed source turns. Reader inputs averaged 8,184 bytes and peaked at 8,192.

Storage counts all durable mock S3 objects before closing, including Table metadata and write history. Sizes vary with batching. The live raw-only trial measured 26,191,003 bytes. The table compares zero-budget replays of all three approaches. Vector counts exclude queries.

The raw-only run used 189 OpenRouter Qwen3 embedding batches ($0.002057) and 252 direct OpenAI GPT-6 Luna Flex calls for reading and grading ($0.030443). Total incremental cost was $0.032499813 against a $0.095 cap. Cached inputs and grades were reused. Both controls replayed at zero spend. All three sets of scores and traces replayed byte for byte.

```powershell
foreach ($v in 'control','fact-only','raw-only') {
    go run ./cmd/locomo -focus-trial $v -limit 18 -mode focused -kib 8 -read -openai -n 0 -budget 0
}
```

### Raw retrieval and semantic chunk fusion at 8 KiB

These five runner-only trials reuse the same 180 questions, Table VECTOR8 storage, query embeddings, reader, grader and chronological packing as raw-only. They require no generation at ingestion. Each caps reader evidence at 8,192 bytes.

- `raw-lexical` adds the existing BM25 keyword ranking to vector ranks using reciprocal rank fusion (constant 60, lexical weight 0.35).
- `raw-neighbors` keeps the first eight matches, promotes their preceding and following turns in the same session, then fills from the remaining ranking. Each turn is eligible once.
- `raw-both` runs lexical fusion before neighbor promotion.
- `raw-chunks` embeds speaker-prefixed sentences. Within a turn, merge adjacent sentences whose cosine similarity exceeds the history's median for adjacent sentences in the same turn. Sum their vectors and store one row per resulting chunk.
- `raw-fused` uses the same chunks. For each of the top 12 hits, promote its closest positive-cosine partner from ranks 13–200 in another session. Skip identical text and previously chosen partners. The association is computed at query time. Keep original dates and speaker attribution for both chunks.

| Trial | Correct /180 | Accuracy | Multi-hop /23 | Gains / losses vs raw | Stored vectors | Incremental USD |
|---|---:|---:|---:|---:|---:|---:|
| Focused control | 143 | 79.44% | 15 | — | 6,803 | cached |
| Raw only | 134 | 74.44% | 13 | — | 5,882 | cached |
| Lexical | 137 | 76.11% | 13 | 9 / 6 | 5,882 | 0.030548153 |
| Neighbors | 133 | 73.89% | 14 | 6 / 7 | 5,882 | 0.030287110 |
| Lexical + neighbors | 139 | 77.22% | 15 | 8 / 3 | 5,882 | 0.030204054 |
| Semantic chunks | 135 | 75.00% | 14 | 12 / 11 | 11,504 | 0.020275351 |
| Cross-session chunk pairs | 138 | 76.67% | 14 | 13 / 9 | 11,504 | 0.024805706 |

Combining lexical search and neighbors beat raw-only in three histories, tied six and lost one. Only lexical search alone recovered one of the eight original multi-hop misses (Tim's books, conv-43/4). Chunk pairing changed 149 contexts, gained six answers and lost three compared to chunks alone. It got 103/140 standard questions and 35/40 adversarial questions, versus 102/140 and 37/40 for lexical plus neighbors. The one-answer difference is too small to establish an accuracy advantage.

Measured mock S3 storage including metadata and write history was about 26.2 MB for the three raw variants versus 50.4–50.5 MB for chunks. Each run had an independent $0.095 cap. Direct OpenAI Luna Flex answered and graded uncached prompts. All Qwen3 message, sentence and query embeddings came from the OpenRouter cache. The five trials together cost $0.136120374 incrementally. Cache sharing makes these costs unsuitable for estimating cold-start prices. All six raw variants reproduced their scores and traces byte for byte at zero spend.

```powershell
foreach ($v in 'raw-only','raw-lexical','raw-neighbors','raw-both','raw-chunks','raw-fused') {
    go run ./cmd/locomo -focus-trial $v -limit 18 -mode focused -kib 8 -read -openai -n 0 -budget 0
}
```

### Full LoCoMo validation of raw messages with lexical search and neighbors

The 8 KiB trial uses the unchanged `raw-both` configuration from the 180-question pilot. It stores 5,882 raw message vectors, skips ingestion-time generation, adds BM25 ranks to Qwen3 vector ranks and promotes immediate neighbors of the top eight results. The focused baseline uses 6,803 message and episode vectors with compact facts. Both use the same Luna reader prompt and grader.

| Questions | Focused baseline | Raw + lexical + neighbors | Gains / losses |
|---|---:|---:|---:|
| All | 1,607/1,986 (80.92%) | 1,568/1,986 (78.95%) | 79 / 118 |
| Original pilot | 143/180 (79.44%) | 139/180 (77.22%) | 6 / 10 |
| Outside the pilot | 1,464/1,806 (81.06%) | 1,429/1,806 (79.13%) | 73 / 108 |
| Standard | 1,204/1,540 (78.18%) | 1,162/1,540 (75.45%) | 68 / 110 |
| Multi-hop | 172/282 | 153/282 | 14 / 33 |
| Temporal | 250/321 | 249/321 | 18 / 19 |
| Open-domain | 49/96 | 51/96 | 6 / 4 |
| Single-hop | 733/841 | 709/841 | 30 / 54 |
| Adversarial | 403/446 | 406/446 | 11 / 8 |

Raw combined scored lower in eight histories and tied two. The difference was −1.96 percentage points using unrounded scores. Resampling ten paired histories with replacement (10,000 draws, Python Random seed 42, weighted by question count) gave a 95% interval of −3.20 to −0.78 points. This reflects variation across histories only. Questions outside the pilot still share its ten histories.

The full runner keeps repeated question text at each original position. Batch numbers 1–5 select question indices by remainder modulo five within each history. All original indices occurred exactly once. The zero-budget baseline replay matched all saved grades. A combined offline replay matched all raw batch answers, evidence and grades, including the pilot. All 135,088 displayed turns matched the source transcript by date, speaker and text. Mean evidence was 8,184 bytes and peak evidence was 8,192.

| Batch | Questions | Raw correct | Accounted USD |
|---|---:|---:|---:|
| 1 | 400 | 323 | 0.059868714 |
| 2 | 399 | 312 | 0.058451766 |
| 3 | 398 | 315 | 0.059979815 |
| 4 | 396 | 317 | 0.059541210 |
| 5 | 393 | 301 | 0.058691662 |

Each batch had a $0.095 cap. Incremental cost totaled $0.296533167 for 2,755 direct OpenAI GPT-6 Luna Flex calls, including grading. All OpenRouter Qwen3 embeddings were cached. Prior cache creation is excluded.

Replay all questions locally with spending disabled. Batch 0 requires a zero budget.

```powershell
foreach ($v in 'control','raw-both') {
    go run ./cmd/locomo -focus-trial $v -trial-batch 0 -mode focused -kib 8 -read -openai -n 0 -budget 0
}
```

### Four changes to raw retrieval at 8 KiB

Each trial starts from `raw-both` and retains 5,882 raw rows and one VECTOR8 embedding per row. Each uses the same GPT-6 Luna Flex reader and grader through OpenAI. Only Qwen3 embeddings use OpenRouter. The runner never passes reference answers, evidence labels or question categories to retrieval.

- `raw-speaker` favors speakers named in the question and turns with a highly ranked adjacent message.
- `raw-context` includes the preceding turn from the same session in the embedding input. The stored message and displayed text stay unchanged.
- `raw-extract` keeps the first 16 turns intact and selects one original sentence per later turn using query overlap and sentence length, with a preference for statements.
- `raw-route` uses the question wording to favor time expressions, alternate speakers or spread hits across sessions. Other questions expand four hits instead of eight.
- `raw-combined` embeds with context, fuses vector and BM25 ranks, applies speaker and neighbor weighting, routes the results and finally extracts sentences.

| Variant | Correct / 1,986 | Accuracy | Gains / losses vs raw | Gains / losses vs focused | Accounted USD |
|---|---:|---:|---:|---:|---:|
| Speaker and neighbor weighting | 1,583 | 79.71% | 84 / 69 | 85 / 109 | 0.519357083 |
| Previous-turn embeddings | 1,566 | 78.85% | 95 / 97 | 82 / 123 | 0.383501118 |
| Sentence extraction | 1,571 | 79.10% | 95 / 92 | 92 / 128 | 0.671111813 |
| Question routing | 1,550 | 78.05% | 55 / 73 | 75 / 132 | 0.671912165 |
| All four | 1,577 | 79.41% | 110 / 101 | 83 / 113 | 0.328462712 |

Speaker and neighbor weighting gained 15 answers over raw retrieval (1,568 correct) and trailed focused retrieval (1,607 correct) by 24. The later speaker-selective library scored 1,593. All variants peaked at 8,192 bytes of reader evidence.

Sixteen of the original 25 batches stopped at their spending guards. The original attempts accounted for $2.088669097 including retained reservations. Resuming those 16 batches from cache filled 3,090 missing grades for $0.485675794, bringing the total to $2.574344891 under the $2.75 limit. Each invocation had a $0.095 cap. The largest retry accounted for $0.055700956. OpenRouter Qwen3 embeddings were cached on every retry. All previously graded answers kept their verdicts. Zero-budget replays reproduced every context, answer and grade across 9,930 question-variant pairs.

```powershell
foreach ($v in 'speaker','context','extract','route','combined') {
    go run ./cmd/locomo -focus-trial "raw-$v" -trial-batch 0 -mode focused -kib 8 -read -openai -n 0 -budget 0
}
```

### Speaker-aware ranking on focused retrieval at 8 KiB

The `speaker` trial applies the same ranking as `raw-speaker` after focused message and episode rank fusion. It favors named speakers and messages with highly ranked adjacent turns. The original 16 verbatim slots, speaker filter for compact facts, chronological packing, reader and judge stay unchanged. Ingestion still requires generated facts, reused here from cache.

| Questions | Focused | Focused + speaker | Gains / losses |
|---|---:|---:|---:|
| All | 1,607/1,986 (80.92%) | 1,589/1,986 (80.01%) | 60 / 78 |
| Multi-hop | 172/282 | 173/282 | 15 / 14 |
| Temporal | 250/321 | 250/321 | 12 / 12 |
| Open-domain | 49/96 | 48/96 | 3 / 4 |
| Single-hop | 733/841 | 725/841 | 21 / 29 |
| Adversarial | 403/446 | 393/446 | 9 / 19 |

The difference was −0.91 percentage points. Resampling ten paired histories with replacement (10,000 draws, Python Random seed 42, weighted by question count) gave a 95% interval of −2.18 to +0.28 points. The best raw variant in the preceding comparison scored 1,583/1,986 without generation at ingestion.

The first four batches used standard-tier GPT-6 Luna through OpenAI and stopped at the spending guard. A cache audit recovered 812 graded questions. After enabling Flex for this trial, batch five covered 393 questions and two disjoint batches covered the remaining 391 and 390. All seven batches had $0.095 caps. Accounted costs were $0.092031411, $0.093442604, $0.092883308, $0.091922414, $0.064675663, $0.061093667 and $0.059821315. Total accounted cost was $0.555870382 including retained reservations, with approximately $0.46014 in successful calls. All Qwen3 embeddings were cached.

The control replay matched all original grades. The speaker replay matched all 1,986 evidence strings, answers and grades across the four disjoint result sets. Evidence peaked at 8,192 bytes.

```powershell
go run ./cmd/locomo -focus-trial speaker -trial-batch 0 -mode focused -kib 8 -read -openai -n 0 -budget 0
```

### Evidence selection at 8 KiB

These five trials change retrieval only. They share the library's 5,882 contextual message embeddings, BM25 and vector fusion, speaker and adjacent-turn weighting, GPT-6 Luna Flex reader and grader. Luna uses OpenAI directly. All Qwen3 embeddings were cached. No trial generates text during ingestion.

- `raw-pack-selective` keeps eight turns verbatim, then keeps turns 9–24 intact for speakers named in the question. With no named speaker it keeps the original 16.
- `raw-pack-sentences` adds at most one original sentence to shortened turns when it matches a content word or supplies adjacent numeric, timing or explanatory context.
- `raw-pack-pairs` keeps an adjacent question and reply from different speakers together if the reply has at most 12 words or begins with a confirmation, denial or reference. Each pair competes for space at the stronger rank and must fit in full.
- `raw-pack-simple` skips question routing and explicit neighbor promotion. The initial score still includes adjacent-turn rank.
- `raw-pack-all` combines these changes. Intact pairs take precedence over shortening.

| Method | Correct / 1,986 | Accuracy | Gains / losses vs library | Multi-hop | Temporal | Open | Single-hop | Adversarial | USD |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Historical focused | 1,607 | 80.92% | — | 172 | 250 | 49 | 733 | 403 | cached |
| Prior library baseline | 1,577 | 79.41% | — | 152 | 250 | 49 | 713 | 413 | cached |
| Speaker-selective | 1,593 | 80.21% | 64 / 48 | 155 | 257 | 50 | 722 | 409 | 0.326923354 |
| Extra sentence | 1,575 | 79.31% | 53 / 55 | 148 | 250 | 47 | 722 | 408 | 0.325922039 |
| Question and reply | 1,575 | 79.31% | 65 / 67 | 139 | 251 | 49 | 722 | 414 | 0.326448759 |
| Simpler ranking | 1,589 | 80.01% | 65 / 53 | 154 | 248 | 48 | 734 | 405 | 0.328507058 |
| All four | 1,586 | 79.86% | 85 / 76 | 149 | 254 | 47 | 728 | 408 | 0.324501661 |

Speaker-selective compression gained 16 answers over the library and trailed the historical focused approach by 14. It improved eight histories out of ten. Its 95% paired bootstrap interval against the library spans −0.25 to +1.71 percentage points (10,000 resamples of ten histories, weighted by question count, Python Random seed 42). This is an exploratory result on the same histories used for development.

Each method covered all question positions once over five disjoint batches. Across 25 batches with a $0.095 cap each, 13,915 direct OpenAI calls including grading cost $1.632302871 in total. The largest batch cost $0.066213468. Cache-only replays matched every evidence string and grade. Four repeated-question answers differed in wording between batch runs and the shared cache, once for pairs, twice for simpler ranking and once for all four. Peak evidence was 8,192 bytes for every method.

```powershell
foreach ($v in 'selective','sentences','pairs','simple','all') {
    go run ./cmd/locomo -focus-trial "raw-pack-$v" -trial-batch 0 -mode focused -kib 8 -read -openai -n 0 -budget 0
}
```

### Speaker-selective compression with simpler ranking

The follow-up `raw-pack-duo` combines the selective window with simpler ranking and keeps single-sentence extraction. It skips question routing, explicit neighbor promotion and question-reply pairing. With the same 8 KiB budget it scored **1,584/1,986 (79.76%)**, including 1,178/1,540 standard and 406/446 adversarial answers. It gained 80 and lost 73 against the prior library baseline. It finished nine answers behind selective compression alone, five behind simpler ranking alone and 23 behind the historical focused baseline. The 95% paired history bootstrap interval against the library was −1.09 to +1.56 percentage points using the same procedure as above.

Five disjoint batches cost $0.325645258 total, with a maximum of $0.066172371. Direct OpenAI Luna Flex handled reading and grading. All Qwen3 embeddings were cached. A zero-budget replay matched all evidence strings, answers and grades. Peak evidence was 8,192 bytes.

```powershell
go run ./cmd/locomo -focus-trial raw-pack-duo -trial-batch 0 -mode focused -kib 8 -read -openai -n 0 -budget 0
```

### Earlier baselines

Hybrid alternates raw turn and episode hits, starting with a turn, and deduplicates source messages before restoring chronological order. At 8 KiB it scored 1,519/1,986, gaining 99 and losing 48 answers versus episode sources. It improved on nine of ten conversations. At 16 KiB it scored 1,565/1,986, gaining 67 and losing 70. Average context sizes were 7,586 and 15,135 bytes. Both runs used direct OpenAI Luna and cached OpenRouter Qwen3 embeddings with a $0.095 cap per invocation. Initial parallel reads hit the reservation guard and resumed in smaller batches. Aggregate cost tracking for the interrupted batches is incomplete.

Resampling the ten conversations with replacement in pairs across methods (10,000 draws, Python Random seed 42) gave 95% intervals for hybrid minus episode sources of +1.18 to +3.96 percentage points at 8 KiB and −1.09 to +0.89 at 16 KiB. These intervals reflect conversation sampling only.

Among the original three methods, the smallest tested fixed window above 80% was 36 KiB. Raw turns required no LLM calls at ingestion and stored a Qwen3 vector per message. At 36 KiB they averaged 33,592 bytes of evidence and answered 1,605 questions correctly. Episode retrieval averaged 33,894 bytes and answered 1,611 correctly. Both answered 402/446 adversarial questions correctly. On standard questions alone they scored 1,203/1,540 and 1,209/1,540 respectively. Resampling all ten conversations together across methods 10,000 times gave a 95% interval of −0.92 to +1.52 percentage points for episodes minus turns. This captures variation across conversations only.

The original 12 runs replayed with byte-identical contexts, answers and scores. The original grid, merge pilot and Decisions experiments used direct GPT-6 Luna and cached Qwen3 Embedding 8B vectors from OpenRouter. The largest single invocation in those experiments accounted for $0.094682 rounded up. Successful calls reported about $8.54 in total at configured prices. The conservative total was $11.69 including reservations retained after failed or interrupted calls. These figures exclude hybrid and previous cache generation and are not an invoice.

### Message-level rank fusion at 8 KiB

[MemLoc](https://arxiv.org/html/2609.07093v2) combines turn and event retrieval to find relevant passages. [Hindsight](https://arxiv.org/html/2512.12818v1) and [True Memory](https://arxiv.org/html/2605.04897v1) use reciprocal rank fusion across search results. This experiment borrows those ideas using the two Qwen3 rankings already available in hybrid. It adds no new index, model call or write step. It does scan and sort the retrieved candidates in memory.

Each message gets 1/(60 + turn rank) plus 1/(60 + episode rank). Both ranks start at 1. Expand the ranked episodes into messages and assign every member of an episode the midpoint of its occupied positions. This puts both lists on a message scale and avoids favoring whichever turn came first in an episode. Pack individual messages by score and present them in time order. The reader and judge stay fixed.

Fusion scored 1,541/1,986, gaining 88 and losing 66 compared with alternating hybrid. It improved on eight conversations. The paired 95% bootstrap interval for the gain was −0.15 to +2.36 percentage points using the same protocol as above. The biggest net changes were +17 temporal and +11 multi-hop. Fusion used 7,631 bytes on average. The largest context was 7,898 bytes.

On 1,531 questions with valid evidence labels, all labeled speaker and message strings appeared in 1,283 fusion contexts (83.8%) versus 1,229 hybrid contexts (80.3%). This text match cannot distinguish identical repeated lines. Of 398 fusion errors on these questions, 233 already contained all labeled messages. Labels may omit relevant context.

The notes variant adapts [LongMemEval's reading experiment](https://arxiv.org/html/2410.10813v1). It asks Luna for short dated facts with speaker attribution before the answer in one JSON response. Only the answer goes to the unchanged judge. It reuses the exact fusion contexts, keeping the 8 KiB cap on retrieved evidence. Notes consume extra output tokens. The first two conversations improved from 239 to 241 correct out of 304. The full set, including that pilot, reached 1,553/1,986. Notes gained 58 answers over fusion and lost 46. Relative to hybrid, the gain was 34 answers (+1.71 percentage points, paired bootstrap interval +0.23 to +3.15). Temporal and multi-hop each gained 17. On standard questions alone the result was 1,142/1,540 (74.16%).

Fusion and notes replayed byte-identically with zero budget. At configured rates the runner accounted for $0.495 for fusion and $0.627 for notes including the pilot. Both used cached Qwen3 vectors from OpenRouter and direct OpenAI Luna. The largest invocation accounted for $0.06263 rounded up. These estimates exclude preexisting caches.

### Contextual embeddings at 8 KiB

At ingestion, Luna reads up to 20 dated turns from one session and suggests short hints for ambiguous references and dates. Only the search text sent to Qwen3 includes the hint. Table retains the original message, and the episode index, query embeddings, fusion rule, chronological packing, notes reader and judge are unchanged. Neither questions nor labels enter hint generation. The reader never sees the hints. This tests whether contextual embeddings select better evidence.

Luna annotated 843 of 5,882 messages across 399 pages. A hint can be wrong, especially when nearby turns discuss similar events. Selection changed on 1,970 of 1,986 questions. Contexts averaged 7,626 bytes and peaked at 7,903 bytes. All labeled lines appeared for 1,295/1,531 questions (84.59%), up from 1,283 (83.80%). The net changes were +8 single-hop, +5 temporal, +3 open-domain and −4 multi-hop.

Contextual embeddings scored 1,548/1,986 versus 1,553 for fusion with notes. They gained 47 answers and lost 52, a difference of −0.25 percentage points (paired conversation bootstrap interval −1.14 to +0.55). Multi-hop lost six, temporal gained two, open-domain lost one, single-hop lost two and adversarial gained two. The additional ingestion work did not improve overall accuracy.

Direct OpenAI Luna generated the hints, notes, answers and grades. OpenRouter served Qwen3 embeddings only. The runner accounted for $0.8114 across all batches including $0.1913 for preparation, with a $0.095 per-invocation cap. One preparation batch stopped at $0.09305 rounded up and resumed from cache. Existing episode and query caches were reused. Contexts, answers and scores replayed byte-for-byte at zero budget.

### Where evidence goes missing

An offline diagnostic on 1,531 questions with valid evidence labels checked whether all labeled messages were selected. At 8 KiB, independent turns covered 75.2% and episode sources covered 76.4%. Including one neighboring message on either side of each matched turn within the same session reduced coverage to 72.7%. Alternating hits from both rankings, counting each message only once, covered 80.3%. These are evidence measurements only. At 36 KiB, 266 of the 327 incorrect source answers with labels already included all labeled messages. Labels can be incomplete, and the run omitted images.

### Decisions

The [OpenAI Decisions API](https://developers.openai.com/api/docs/guides/decisions) chose a representation and window given only the question. It picked 4 or 8 KiB for 1,976 questions and scored 1,407/1,986 (70.8%). Choosing only the representation with a fixed 16 KiB window scored 1,555/1,986, below the 1,568 for episode-sourced messages.

For a second experiment, Decisions sees the question and initial answer. It decides whether to keep the answer or read the 36 KiB source context instead. Each review run had one refusal, which retained the initial answer. Neither decision sees the reference, category, evidence labels or grades. These are policy replays using the exact saved answers and grades for each route. They measure evidence volume and accuracy, not live latency.

| Initial representation and budget | Wider reads | Correct | Accuracy | Mean total evidence |
|---|---:|---:|---:|---:|
| Episode sources, 8 KiB | 760 | 1,567 | 78.9% | 20.0 KiB |
| Episode sources, 16 KiB | 696 | 1,611 | 81.1% | 26.3 KiB |
| Episode sources, 8 or 16 KiB | 731 | 1,592 | 80.2% | 23.1 KiB |
| Episode sources, fixed 36 KiB | 0 | 1,611 | 81.1% | 33.1 KiB |
| Independent turns, 16 KiB | 678 | 1,567 | 78.9% | 25.9 KiB |

The 16 KiB review recovered 58 answers and lost 15. The exploratory mixed policy starts at 8 KiB when the question-only decision requests the smallest window, and 16 KiB otherwise. It clears the target by only three answers. Evidence volume includes both reader inputs on retries and excludes prompts, responses and Decisions overhead. All retry policies can still require a 36 KiB read.

An earlier version of Memo used Luna chat completions to merge related episodes. On the first two histories (304 questions, 8 KiB), enabling it reduced summary accuracy from 228 to 174 correct and source accuracy from 221 to 139. The runner reused cached decisions. Keeping whole merged items can exclude large ones entirely.

### Reproduction

With the dataset and caches present, use the following PowerShell commands from the repository root. Each controlled configuration has separate context, answer and score files. The original five-way results remain intact.

```powershell
foreach ($size in 4, 8, 16, 36) {
    foreach ($method in 'episodes', 'sources', 'turns', 'hybrid') {
        if ($method -eq 'hybrid' -and $size -notin 8, 16) { continue }
        foreach ($phase in '-prepare', '-read', '-judge') {
            go run ./cmd/locomo -openai -n 0 -budget 0 -mode $method -kib $size $phase
            if ($LASTEXITCODE) { throw "Failed $method $size $phase" }
        }
    }
}
foreach ($phase in '-prepare', '-read', '-judge') {
    go run ./cmd/locomo -openai -n 0 -budget 0 -mode fusion -kib 8 $phase
    if ($LASTEXITCODE) { throw "Failed fusion $phase" }
    go run ./cmd/locomo -openai -n 0 -budget 0 -mode contextual -kib 8 $phase
    if ($LASTEXITCODE) { throw "Failed contextual $phase" }
    foreach ($method in 'distilled', 'focused') {
        go run ./cmd/locomo -openai -n 0 -budget 0 -mode $method -kib 8 $phase
        if ($LASTEXITCODE) { throw "Failed $method $phase" }
    }
}
foreach ($phase in '-read', '-judge') {
    go run ./cmd/locomo -openai -n 0 -budget 0 -mode notes -kib 8 $phase
    if ($LASTEXITCODE) { throw "Failed notes $phase" }
}
go run ./cmd/locomo -openai -n 0 -budget 0 -decisions
go run ./cmd/locomo -openai -n 0 -budget 0 -decisions -mode sources -kib 8
go run ./cmd/locomo -openai -n 0 -budget 0 -decisions -mode sources -kib 16
go run ./cmd/locomo -openai -n 0 -budget 0 -decisions -mode turns -kib 16
python cmd/locomo/grid.py
```

The merge pilot is historical. The current runner creates immutable episodes.

## Source messages

The `sources` experiment uses the existing unmerged Table bank. Qwen3 ranks the episodes through `Bank.Recall`. In rank order, the runner takes each episode's original messages if the whole group fits. It reserves 36 KiB per question, counting a date per message, then restores dialogue order and prints a date once per day. The reader saw 33,894 bytes on average. No extra index, reranker or change to the library was needed.

The reader checks speaker attribution, distinguishes a hypothetical question from an unsupported premise, and uses the conversation dates for relative times. A 20 KiB pilot scored 73/100 on the fixed development questions. Increasing the ceiling to 36 KiB with the same prompt scored 77/100. The following full run includes the development questions.

| Text-only LoCoMo | Correct | Accuracy |
|---|---:|---:|
| Multi-hop | 183/282 | 64.9% |
| Temporal | 255/321 | 79.4% |
| Open-domain | 46/96 | 47.9% |
| Single-hop | 725/841 | 86.2% |
| Standard (categories 1–4) | 1,209/1,540 | 78.5% |
| Adversarial | 402/446 | 90.1% |
| **All** | **1,611/1,986** | **81.1%** |

GPT-6 Luna read and graded each question independently with the existing rubric, one candidate per judge prompt. The judge saw only the question, reference and candidate. As in the five-way run, unsupported adversarial premises use the abstention reference unless the dataset supplies an answer. All 1,986 entries retain their original weight, including repeated prompts. This is a local model-judged result. The context budget, reader prompt and judge candidate set all differ from the 4 KiB comparison, so the score difference cannot be attributed to retrieval alone.

The experiment draws on [MAPE's raw-evidence ablation](https://arxiv.org/pdf/2611.17068#page=16) and [chronological presentation after relevance selection](https://arxiv.org/pdf/2612.40094#page=5). Here selection operates on whole episodes.

### Reproduce from cache

```sh
go run ./cmd/locomo -mode sources -openai -n 0 -prepare -budget 0
go run ./cmd/locomo -mode sources -openai -n 0 -read -budget 0
go run ./cmd/locomo -mode sources -openai -n 0 -judge -budget 0
```

The offline replay rebuilt all ten contexts and answer sets plus `.locomo/qa/locomo-sources-10.scores` byte for byte. It requires the local model cache and dataset. For a paid run use `-budget 0.095` per invocation. On a warm embedding and episode cache, increase `-read -limit` by five questions per history at a time to populate the response cache, then omit `-limit` to save the complete answer sets. If a budget check stops a phase, the same command can reuse completed calls. Each invocation has a separate allowance.

New Luna calls went directly to OpenAI. Qwen3 Embedding 8B vectors from OpenRouter and previous Luna episode summaries were cached. One counting question exhausted the initial 1,024-token output allowance, so the remaining uncached reader calls used the usual 4,096-token ceiling. The runner accounted for about $1.84 across pilots, reading and grading, including retained reservations on interrupted runs. The maximum accounted in a single run was $0.09431 rounded up. This is client-side accounting, not an invoice.

## Relative dates and chronological packing

`go run ./cmd/locomo -packing -openai -budget 0.09` compares four ways to present the same vector-ranked episodes on the 100 development questions. All variants count dates and annotations toward the 4,096-byte limit.

| Variant | Standard /80 | Temporal /21 | Adversarial /20 | All /100 | Gains | Losses |
|---|---:|---:|---:|---:|---:|---:|
| Control | 53 | 14 | 16 | 69 | — | — |
| Date annotations | 52 | 13 | 14 | 66 | 0 | 3 |
| Chronological packing | 54 | 15 | 16 | 70 | 3 | 2 |
| Both | 52 | 14 | 16 | 68 | 2 | 3 |

Temporal questions are a subset of standard questions. For single-day episodes, the date rule keeps the original narrative and adds calendar dates for yesterday, tomorrow and adjacent days, weeks, months and years. It assumes the episode date is the anchor and weeks start on Monday. Chronological packing selects whole episodes in relevance order, skips ones too large for the remaining space, then sorts by start time.

Chronological packing gained one temporal answer and traded two adversarial gains for two losses. The sample gives little reason to change the default. Four baseline verdicts differed from the context size experiment despite the same total score. Compare the four variants within this run.

The 374 new direct OpenAI GPT-6 Luna calls cost $0.047478018 by the runner's accounting. All Qwen3 embeddings were cached. Replacing `-budget 0.09` with `-budget 0` reproduced `.locomo/packing.json` byte for byte.

## Reranking at 4 KiB

`go run ./cmd/locomo -rerank -openai -budget 0.09` compares vector order with one GPT-6 Luna ranking call per question on the same 100 questions as the context size experiment. Luna sees the first 20 dated episode summaries and selects relevant records in priority order. The runner moves those records to the front and leaves all others in vector order. Both readers receive up to 4,096 bytes of summaries. The ranking prompt is additional input outside that allowance.

| Question type | Vector | Reranked | Gains | Losses |
|---|---:|---:|---:|---:|
| Multi-hop | 10/20 | 13/20 | 3 | 0 |
| Temporal | 13/21 | 14/21 | 1 | 0 |
| Open-domain | 3/9 | 3/9 | 0 | 0 |
| Single-hop | 24/30 | 23/30 | 0 | 1 |
| Adversarial | 16/20 | 15/20 | 2 | 3 |
| Overall | 66/100 | 68/100 | 6 | 4 |

Three histories improved, three declined and four tied. Luna judged the paired answers anonymously. Seven control verdicts differed from the context size run with a different candidate set (66 versus 69 correct). The two-answer gain is too small to justify a ranking call by default.

The runner accounted for $0.045937504 across 222 new direct OpenAI Luna calls including ranking, reading and judging. All Qwen3 embeddings were cached. Replacing `-budget 0.09` with `-budget 0` reproduced `.locomo/rerank.json` byte for byte.

## Context size

`go run ./cmd/locomo -windows -openai -budget 0.09` compares the same 100 development questions using one ranked list of unmerged episodes per question. The reader gets whole dated summaries up to each UTF-8 byte limit. Adaptive uses the 4 KiB answer unless it starts with “Not enough information” after trimming whitespace and ignoring case. It then takes the 16 KiB answer already generated for the comparison.

| Context | Standard /80 | Adversarial /20 | All /100 | Gains | Losses |
|---|---:|---:|---:|---:|---:|
| 4 KiB | 54 | 15 | 69 | — | — |
| 8 KiB | 56 | 14 | 70 | 4 | 3 |
| 16 KiB | 57 | 11 | 68 | 5 | 6 |
| Adaptive | 55 | 12 | 67 | 1 | 3 |

Multi-hop scores rose from 10/20 to 12/20 and 13/20 as the fixed window grew. Adaptive retried 17 times, recovering one temporal answer and losing three correct adversarial abstentions. The one-answer advantage at 8 KiB is too small to justify changing the default.

Luna graded distinct answers together anonymously. The 4 KiB score varies with the judge's candidate set, so compare within this run. The 285 new direct OpenAI GPT-6 Luna calls cost $0.068223 by the runner's accounting. Qwen3 embeddings were cached. Replaying with `-budget 0` reproduced `.locomo/windows.json` byte for byte.

## Replacing summaries with original messages

`go run ./cmd/locomo -compose -openai -limit 50 -budget 0.09` compares 50 distinct questions per history against saved unmerged Memo answers. For questions starting with a date, duration or quotation pattern, the runner takes the first 20 vector hits and replaces each matching summary with its highest-scoring original message, speaker and date. It keeps unmatched summaries, vector order and the 4 KiB limit. Other questions use the usual summary context.

| Paired sample | Summaries | Replacement |
|---|---:|---:|
| All questions | 353/500 (70.6%) | 340/500 (68.0%) |
| Questions matching the rule | 50/78 | 37/78 |
| Temporal category | 51/81 | 40/81 |
| Usual development sample | 65/100 | 61/100 |

These subsets overlap. Replacement gained five answers and lost 18. Keep summaries as the default. This tests message selection within retrieved episodes only. Independently indexed turns can retrieve other messages.

Luna graded both answers together anonymously. The 557 new direct OpenAI Luna calls cost $0.034466 by the runner's accounting. All Qwen vectors were cached. Replacing `-budget 0.09` with `-budget 0` reproduced `.locomo/compose.json` byte for byte.

## Episode generation

The experimental `-facts` prompt asks Luna for short, attributed facts, exact names and quantities, explicit corrections and a distinction between plans and completed events. The reader, Qwen model, vector ranking and 4 KiB context budget stay fixed. The original prompt remains the default.

| Paired answer score | Baseline | Factual |
|---|---:|---:|
| Multi-hop | 8/15 | 6/15 |
| Temporal | 15/21 | 16/21 |
| Open-domain | 0/3 | 0/3 |
| Single-hop | 28/35 | 30/35 |
| Adversarial | 25/26 | 20/26 |
| Overall | 76/100 | 72/100 |

The first four histories required 145 generation pages. Their 40 questions from the usual development sample scored 28 versus 27. To reuse the regenerated episodes, we added the next 15 distinct questions in hash order per history. These extra 60 scored 48 versus 45. This four-history sample differs from the default ten-history sample. Each question used the saved Memo answer and a new answer, graded together anonymously by Luna. The factual prompt gained six answers and lost ten, with the largest drop on unsupported premises.

| Retrieval on 580 labeled questions | Baseline | Factual |
|---|---:|---:|
| Recall@1 | 52.1% | 54.4% |
| Recall@5 | 77.2% | 80.2% |
| Recall@10 | 86.6% | 87.3% |
| MRR@10 | 0.688 | 0.709 |
| Recall@4KiB | 82.0% | 83.2% |

Retrieving more labeled turns did not improve overall answer accuracy in this sample. Both retrieval runs used the cache. The initial OpenRouter run accounted for $0.077114 including Qwen. Direct OpenAI Luna reading and judging for the additional questions accounted for $0.011554 at [standard token rates](https://developers.openai.com/api/docs/pricing), before credits. Total accounted cost was $0.08867. The full paired result reproduced byte for byte offline.

```sh
go run ./cmd/locomo -facts -only conv-26,conv-30,conv-41,conv-42 -limit 25 -openai -budget 0
go run ./cmd/locomo -qwen -n 4 -budget 0
go run ./cmd/locomo -facts -qwen -n 4 -budget 0
```

Omit `-limit 25` to replay just the original 40. Answer comparisons require saved `.locomo/qa/episodes-*.answers` files and write per-question verdicts to `.locomo/facts.json`.

## Retrieval experiments

`go run ./cmd/locomo -compare` tests the same 100 development questions with GPT-6 Luna reading and judging. Each variant gets 4 KiB of context. Each individual change starts from the vector-ranked, summary-only control. Gains and losses count questions that changed from incorrect to correct or vice versa relative to that control.

| Variant | All /100 | Standard /80 | Adversarial /20 | Gains | Losses |
|---|---:|---:|---:|---:|---:|
| Control | 67 | 51 | 16 | — | — |
| Append all original messages per episode | 55 | 37 | 18 | 5 | 17 |
| Hybrid ranking | 67 | 50 | 17 | 6 | 6 |
| Append one matching message per episode | 60 | 45 | 15 | 2 | 9 |
| Prefer distinct dates | 63 | 47 | 16 | 2 | 6 |
| Hybrid + one match + distinct dates | 63 | 49 | 14 | 5 | 9 |

Hybrid ranking combines vector and keyword ranks using reciprocal rank fusion. The keyword score favors matches on rare question words in the original messages. The selective variant appends the highest-scoring message only if its score is positive. Date diversity delays repeats of the same UTC day. Adding messages leaves less room for other episodes. None of the changes improved overall accuracy, so the default reader still uses summaries alone.

The same cached control answers scored 65/100 in the default run below and 67/100 here. Luna grades distinct anonymous answers together, and the candidate set changed. Compare scores within each run. This small sample does not establish a general improvement.

The comparison reused the summaries and Qwen vectors. It made 546 new Luna calls for $0.06767842 total. New reader and judge calls were capped at 1,024 output tokens. Replaying with `-compare -budget 0` reproduced the same per-question results in `.locomo/comparison.json` with zero calls.

## Default development run

`go run ./cmd/locomo` selects ten distinct questions per history by a stable hash of the history ID and question. It targets two multi-hop, two temporal, one open-domain, three single-hop and two adversarial questions. When a category runs short, the next distinct question fills the slot. This is a development sample, so compare it separately from the full evaluation.

| Reader | Correct | New reader cost |
|---|---:|---:|
| GPT-6 Luna | 65/100 | $0.00 cached |
| Mistral 5 Nano | 67/100 | $0.01255 reported |

With `-nano`, both readers see the same unmerged Memo contexts. Luna judges the anonymous candidates alongside any saved baselines. The Nano experiment used about $0.01237 in additional reported grading costs. The price comparison is limited because Luna's reader outputs were already cached. Both scores reproduced with `-nano -budget 0`.

## Answer accuracy

| Benchmark | Questions | Raw turns | Fixed chunks | Memo | Memo with merging | Full context |
|---|---:|---:|---:|---:|---:|---:|
| LoCoMo, categories 1–4 | 1,540 | 66.4% | 32.9% | 66.4% | 39.9% | 82.2% |
| LoCoMo, adversarial | 446 | 76.5% | 84.8% | 79.8% | 86.8% | 69.7% |
| LoCoMo, all | 1,986 | 68.7% | 44.5% | 69.4% | 50.5% | 79.4% |
| LongMemEval Oracle pilot | 60 | 66.7% | 41.7% | 80.0% | 73.3% | 90.0% |
| ConvoMem pilot | 60 | 81.7% | 63.3% | 80.0% | 71.7% | 86.7% |

On standard LoCoMo questions, raw turns answered 1,023 correctly and unmerged Memo answered 1,022. Memo alone got 171 right, raw turns alone got 172 right. Resampling the ten conversations together across methods 10,000 times gave a 95% interval of −2.1 to +1.9 percentage points for Memo minus turns. The interval captures variation across conversations only. Memo's higher evidence recall did not translate into a clear answer advantage.

The retired merging approach lost 407 correct answers compared with unmerged Memo. The first merged episode exceeded the budget for 413 of 1,540 standard questions, compared with zero unmerged episodes. Only 131 of those 413 answers were correct. Clipping may explain part of the gap. Measuring its effect requires a separate run with more space.

| LoCoMo breakdown | Questions | Raw turns | Fixed chunks | Memo | Memo with merging | Full context |
|---|---:|---:|---:|---:|---:|---:|
| Multi-hop | 282 | 38.7% | 11.7% | 42.2% | 22.0% | 65.2% |
| Temporal | 321 | 70.1% | 23.4% | 63.9% | 40.8% | 83.8% |
| Open domain | 96 | 42.7% | 29.2% | 37.5% | 26.0% | 51.0% |
| Single-hop | 841 | 77.1% | 44.0% | 78.7% | 47.2% | 90.8% |

The supplemental [LoCoMo token F1](https://github.com/snap-research/locomo/blob/main/task_eval/evaluation.py) calculation for categories 1–4 gave 40.8%, 21.3%, 38.9%, 25.4% and 48.0% in the same column order. It measures lexical overlap and penalizes verbose answers. Mean evidence sizes were 4,024, 2,821, 3,792, 2,940 and 79,272 bytes respectively.

The reader answered each question independently. The judge saw the question, the reference and a shuffled set of distinct answers. It received no system names, retrieved text or evidence labels. Identical answers received identical grades. Both roles used GPT-6 Luna through OpenRouter. These are single-run model judgments, so the reader and judge may share biases.

## Test conditions

- Raw turns index one speaker and message per result. Fixed chunks group up to 20 turns without crossing a session. Memo partitions the same pages into episodes using Luna. The merged variant also asks Luna whether each episode continues an earlier activity, then regenerates merged narratives from dated fragments. The benchmark uses numbered candidates to make decisions reusable across generated row IDs.
- All four retrieval approaches use Qwen3 Embedding 8B at 4,096 dimensions, Table VECTOR8 cosine ranking and the same query instruction. The input budget is 4,096 UTF-8 bytes including dates. Take whole results in rank order. When even the first result exceeds the budget, use its longest valid UTF-8 prefix. Full context receives the entire dated text history.
- The reader sees a single question and its records. Each history uses a separate bank. Images and image captions are omitted. The benchmark uses cached responses keyed by model and prompt. It preserves the reader's outputs locally under `.locomo/qa` for inspection.
- Repeated questions retain their original weight. Identical reader prompts share one answer. A long merge failed validation during ingestion, so the generation ceiling for rewriting merged narratives was raised from 4,096 to 12,288 output tokens. The reader budget stayed fixed.
- [LoCoMo](https://github.com/snap-research/locomo) covers all 1,986 questions in ten conversations. The main comparison uses the 1,540 questions in categories 1–4, including nine without usable source labels. For adversarial questions the judge accepts abstention or a correction when no explicit reference exists. The two explicit references take precedence. This differs from the upstream multiple-choice setup.
- [LongMemEval Oracle](https://huggingface.co/datasets/xiaowu0162/longmemeval-cleaned) uses the first ten examples per question type in file order. Sessions are sorted by timestamp and the question date is supplied. Oracle provides evidence sessions without the long distractor history of LongMemEval-S.
- [ConvoMem](https://huggingface.co/datasets/Salesforce/ConvoMem) uses ten questions per category from the evidence-only files. The loader takes up to five from the last file in lexical order and fills the remainder from the first. The benchmark uses only the supplied conversations, with synthetic dates to preserve sequence order. It adds no distractors. Both 60-question pilots are exploratory and use the same judge as LoCoMo.

## Published comparison

The GPT-4o-mini rows of [MEMOIR, Table 1](https://arxiv.org/pdf/2611.07631#page=7) report the following mean answer accuracies. These systems used a different model and top-15 retrieval. The published scores cannot establish a head-to-head ranking against the local runs.

| Benchmark | MemoryBank | A-MEM | Zep | Mem0 | Mem0 Graph | MemOS | LiCoMemory |
|---|---:|---:|---:|---:|---:|---:|---:|
| LoCoMo | 31.50% | 48.59% | 44.76% | 54.68% | 56.96% | 58.30% | 57.20% |
| LongMemEval-S | 35.40% | 55.00% | 58.60% | 62.60% | 64.80% | 51.20% | 73.80% |

## Reproduction

Use Go 1.27, Python 3.10+ and NLTK for the supplemental token score. Download LoCoMo as in the [retrieval setup](#locomo-retrieval-benchmark). Set `OPENROUTER` in the environment or root `.env`. The following full evaluation uses separate invocations, each with its own $0.10 ceiling. Uncached phases may stop before finishing. To replay without spending, add `-budget 0` to every Go command.

```powershell
python cmd/locomo/pilots.py
foreach ($dataset in 'locomo','oracle','convo') {
    foreach ($mode in 'turns','chunks','episodes','full') {
        go run ./cmd/locomo -dataset $dataset -mode $mode -prepare -n 0
        if ($LASTEXITCODE) { throw 'Context preparation failed' }
        go run ./cmd/locomo -dataset $dataset -mode $mode -read -n 0
        if ($LASTEXITCODE) { throw 'Reader failed' }
    }
    go run ./cmd/locomo -dataset $dataset -judge -n 0
    if ($LASTEXITCODE) { throw 'Grading failed' }
}
python cmd/locomo/report.py
```

## Historical LoCoMo commands

Run `go run ./cmd/locomo` from the repository root with `locomo10.json` available. The default tests the historical episode baseline on 100 fixed questions across ten histories. It rebuilds the bank with cached Luna summaries and Qwen vectors, then uses the cached reader and judge responses when possible. Full benchmark files are left intact.

| Command | Purpose |
|---|---|
| `go run ./cmd/locomo` | 100 questions with GPT-6 Luna |
| `go run ./cmd/locomo -budget 0` | Cache only, fail on a miss |
| `go run ./cmd/locomo -mode focused -openai -n 0 -kib 8 -budget 0 -read` | Rebuild banks and answer all questions from cache. Use `-prepare` to save contexts and `-judge` to grade the answers. |
| `go run ./cmd/locomo -compare -budget 0` | Replay the [six retrieval variants](BENCHMARKS.md#retrieval-experiments) from cache |
| `go run ./cmd/locomo -facts -only conv-26,conv-30,conv-41,conv-42 -limit 25 -budget 0` | Replay the [episode prompt experiment](BENCHMARKS.md#episode-generation) from cache |
| `go run ./cmd/locomo -nano` | Compare Mistral 5 Nano and Luna on the same 100 contexts |

**Each invocation has a $0.10 ceiling.** Use `-budget` to lower it. All models and retries share one allowance. Before each attempt the runner reserves the maximum output cost and a conservative input allowance based on request bytes and framing. It limits provider rates, settles reported costs and retains reservations for uncertain attempts. It may stop early if the next reservation would exceed the cap. This is a client-side guard, not an account-wide billing limit. A cold cache can exceed the available budget. Each separate command starts a fresh allowance.

Add `-openai` to send uncached Luna requests directly to OpenAI using `OPENAI` from the environment or root `.env`. Both routes share the Luna cache. The guard charges direct calls at standard short-context rates using reported token counts, before any discounts or credits. Direct requests over 64,000 encoded bytes stop before sending. Qwen and Nano still use `OPENROUTER`.

See the [five-way comparison](BENCHMARKS.md) for LoCoMo and two smaller LongMemEval Oracle and ConvoMem pilots. It scores answers separately from the retrieval measurements below.

## LoCoMo retrieval benchmark

Run from the repository root. The [public LoCoMo dataset](https://github.com/snap-research/locomo) and model cache are ignored by Git. Each conversation gets its own Table bank backed by a local mock S3 server.

```sh
curl -fL https://raw.githubusercontent.com/snap-research/locomo/main/data/locomo10.json -o locomo10.json
go test ./...
go run ./cmd/locomo -mode turns -n 0
go run ./cmd/locomo -mode chunks -n 0
go run ./cmd/locomo -mode episodes -n 0
```

Pass `-n 1` to test retrieval on the first conversation or `-n 0` for all ten. For uncached model calls set `OPENROUTER` in the environment or root `.env`. Episode generation uses `openai/gpt-6-luna`.

By default the runner hashes word counts locally. Add `-qwen` to any mode to embed the indexed text and questions through [Qwen3 Embedding 8B on OpenRouter](https://openrouter.ai/qwen/qwen3-embedding-8b). Only questions receive a retrieval instruction. The runner caches Luna responses and Qwen vectors under `.locomo/`. Reported cost covers new calls only. Query vectors are prepared before scoring, so mean retrieval time excludes Qwen API latency.

All runs use Table's VECTOR8 cosine search with 4,096 dimensions. Sessions are split into pages of up to 20 turns. The runner uses text only, orders turns within each session by dialogue order, and excludes adversarial questions and questions without usable evidence IDs.

Recall@k averages the fraction of each question's evidence IDs found in the first k hits. MRR@10 uses the first hit containing any evidence. Recall@4KiB counts whole results in ranked order until the next result would exceed 4,096 UTF-8 bytes of text. These metrics measure source coverage. A retrieved summary may still omit the answer.

### Qwen3 Embedding 8B

Run `go run ./cmd/locomo -qwen -mode episodes -n 0` and substitute `turns` or `chunks` for the baselines. All three runs used the same 1,531 scored questions and shared their cached question vectors. Episodes reused the exact Luna summaries from the lexical baseline. The three successful runs reported $0.00538 in new embedding costs combined. Replaying the cache reproduced these scores without API calls.

| Representation | Recall@1 | Recall@5 | Recall@10 | MRR@10 | Recall@4KiB |
|---|---:|---:|---:|---:|---:|
| Raw turns | 29.5% | 50.9% | 59.4% | 0.444 | 75.2% |
| Fixed chunks | 27.4% | 57.8% | 73.3% | 0.457 | 34.5% |
| Episodes without merging | 50.8% | 77.2% | 86.5% | 0.687 | 82.0% |

### Lexical baseline

All 10 conversations contributed 5,882 turns. Of 1,986 questions, 1,531 were scored. We excluded 446 adversarial cases and nine others without usable labels. The episode run used 399 Luna calls costing $0.157175 in total. Replaying the cache required zero calls.

| Representation | Recall@1 | Recall@5 | Recall@10 | MRR@10 | Recall@4KiB |
|---|---:|---:|---:|---:|---:|
| Raw turns | 11.9% | 21.4% | 29.0% | 0.182 | 43.4% |
| Fixed chunks | 18.3% | 45.1% | 63.8% | 0.345 | 23.4% |
| Episodes without merging | 25.3% | 48.2% | 60.1% | 0.393 | 56.1% |

This is a single text-only retrieval run. Generation and the ordering of tied results can vary. The dataset SHA-256 was `79fa87e90f04081343b8c8debecb80a9a6842b76a7aa537dc9fdf651ea698ff4`.
