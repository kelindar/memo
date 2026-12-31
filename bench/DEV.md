# Fixed development checks

This is a record of earlier evaluations. The commands below refer to revision
`fbfb403`. Use [the Go harness](README.md) for current runs and see
[Library replay](#library-replay) for the single-query results.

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


## Frozen reader comparisons

Each variant makes one reader call per question on a cache miss, using the
baseline judge. Positive budgets apply per batch. The runner checks the
baseline trace hash, verifies IDs and writes separate result files.

| Reader | SupportBench (114) | Gains / losses | LongMemEval-S dev (130) | Gains / losses |
|---|---:|---:|---:|---:|
| Baseline | 66 | — | 117 | — |
| Authority | 76 | 19 / 9 | 116 | 4 / 5 |
| Aggregation and dates | 66 | 11 / 11 | 114 | 3 / 6 |
| Combined | 76 | 19 / 9 | 117 | 5 / 5 |
| Short register rule | 78 | 22 / 10 | — | — |

The split-source SupportBench adapter supplies the complete approved register
for each account. The authority, combined and short variants explicitly
describe that completeness in the instructions. The short version is an
exploratory follow-up on the same questions. It scored 17/18 on overrides
and 9/18 on defaults. No trial improved LongMemEval-S overall.

    python bench/readers.py supportbench authority
    python bench/readers.py longmemeval aggregation
    python bench/readers.py supportbench combined
    python bench/readers.py supportbench brief

## One bank per account

Each of 20 isolated banks contains its account's chats, its approved changes
and the same 2,565 manual windows. The fixture repeats shared documents for
isolation. The embedding cache reuses identical inputs. Each policy is a
snapshot at the evaluation date with the original approval text and date.
The question and supplied agent role remain external. No account register,
expected identifiers or manual search results are appended to the prompt.

| Evidence and reader | Docs | Both | Conflicts | Overrides | Defaults | Overall |
|---|---:|---:|---:|---:|---:|---:|
| Context, generic | 17/26 | 1/26 | 17/26 | 0/18 | 3/18 | 38/114 |
| Balanced, generic | 18/26 | 3/26 | 17/26 | 5/18 | 2/18 | 45/114 |
| Balanced, authority | 19/26 | 4/26 | 17/26 | 15/18 | 2/18 | 57/114 |

Scored packets are capped at 8,192 bytes. Public Context averaged 1,755
tokens, versus 1,769 after applying the existing first-pass balance from
Answer. Both had the same generic reader and judge for the first comparison.
The balanced variant uses only the first packet, without retries. It included
16/18 matching policy headers and 15 full approvals versus zero matching
policy headers in Context. Two chat mentions of ticket IDs in Context were
not approvals. The authority variant never declares a partial register
complete. Larger windows are measured locally for coverage only.

The split-source experiment averaged 7,970 tokens and included the full
register. Its accuracy difference cannot be attributed solely to bank layout.

    python bench/sources.py --unified
    $env:MEMO_FIXTURE = "unified"
    go test -tags bench -run TestDevRetrieval -count=1 -timeout 30m .
    python bench/unified.py
    python bench/unified.py --trial 8192
    python bench/unified.py --trial balanced
    python bench/unified.py --trial authority

### Unified SupportBench at 8,000 evidence tokens

Each of 20 account banks contains its conversations, approved changes
and all 2,565 manual windows. All searches use the same Table in that scope.
The harness verifies membership and reconstructs text from the input rows.
It counts serialized evidence including headers with o200k_base. Instructions,
the question and answer are outside this budget. These are development
experiments on all 114 questions with the same Luna judge. The split-index
workflow above is a different protocol.

| Trial | Correct | Accuracy | Gains/losses vs tokens | Mean/max tokens | Incremental USD |
|---|---:|---:|---:|---:|---:|
| tokens | 58 | 50.88% | 0/0 | 7999/8000 | 0.06376 |
| balance | 61 | 53.51% | 11/8 | 7999/8000 | 0.06152 |
| diversity | 65 | 57.02% | 12/5 | 7999/8000 | 0.05763 |
| combined | 72 | 63.16% | 16/2 | 7998/8000 | 0.06157 |
| complete | 73 | 64.04% | 18/3 | 7998/8000 | 0.06315 |
| continuity | 81 | 71.05% | 29/6 | 7989/8000 | 0.06354 |
| expanded | 81 | 71.05% | 30/7 | 7993/8000 | 0.06438 |
| resolve | 86 | 75.44% | 39/11 | 7989/8000 | 0.07935 |
| windows | 94 | 82.46% | 42/6 | 7981/7988 | 0.07713 |
| anchor | 94 | 82.46% | 40/4 | 7981/7988 | 0.07719 |
| review | 91 | 79.82% | 38/5 | 7981/7988 | 0.08571 |
| pairs | 95 | 83.33% | 41/4 | 7981/7988 | 0.07813 |
| compact | 95 | 83.33% | 40/3 | 7981/7988 | 0.05952 |

The first four trials use the same authority reader, first 16 full hits
and subsequent excerpts. Balance uses Answer's first-pass ranking with
its existing penalty for long messages. Diversity gives speakers equal
shares and redistributes unused space. Combined enables both.

The follow-ups are exploratory. Complete reserves up to 1,000 tokens for
sources of at most 500 tokens each, measured over the full account.
Continuity groups nearby text and adds the requester and date. Expanded
adds reciprocal rank fusion with two cached request paraphrases. Resolve
changes only the reader on continuity packets, explicitly defining the
scope of complete records. Windows uses that reader, interleaves original
and paraphrase ranks, then packs individual turns and passages in source
order. It identifies dialogue by multiple speakers in one stream. Anchor
uses original ranks alone for dialogue while retaining rewritten queries
for single-speaker passages.
Review changes only the reader on anchor packets. Pairs adds the previous
and following turns in the same conversation to each original dialogue
hit before deduplication and packing. Compact reduces their allocation
from half to one third. The same rule applies to every question. Complete
source labels require access to all rows in scope. They cannot be inferred
from the top hits alone. The runner reconstructs sources from the same
fixture ingested into the bank and does not use an additional search index.

After preparing the unified fixture, run from the repository root in PowerShell.
Expansion requires cached rewrites. Scoring defaults to cache only.
To fund missing responses add `--budget .065` to the scoring command.
Each batch contains at most 30 requests.

    $env:MEMO_CANDIDATES = "1"
    $env:MEMO_FIXTURE = "unified"
    go test -tags bench -run '^TestDevRetrieval$' -count=1 -timeout 30m .
    python bench/token_trials.py
    python bench/token_trials.py --searches
    $env:MEMO_FIXTURE = "expanded"
    go test -tags bench -run '^TestDevRetrieval$' -count=1 -timeout 30m .
    python bench/token_trials.py --expand
    python bench/token_trials.py --trial windows
    Remove-Item Env:MEMO_CANDIDATES, Env:MEMO_FIXTURE

### Library replay

The `Bank.Evidence` replay uses one bank per account, no generated records
and no separate index. SupportBench includes the requester and request date
in the 8,000-token budget. The harness reserves 12 tokens for serialization
and checks the resulting packet with o200k_base. It uses the same resolve
reader and judge as the pairs experiment. Both optional rewrites come from
the cached question-only search plan.

| Public API evaluation | Result | Prior comparison |
|---|---:|---|
| SupportBench, original query | 94/114 | Same reader and judge |
| SupportBench, two rewrites | 93/114 | 95/114 in the pairs prototype |
| PrecisionMemBench plain Recall | 68/89 | 68/89 |
| LoCoMo, overall | 1,600/1,986 | 1,600/1,986 |
| LoCoMo, standard | 1,198/1,540 | 1,198/1,540 |
| LongMemEval-S | 437/500 | 437/500 |
| LongMemEval-S abstentions | 29/30 | 29/30 |

The expanded run matched all 114 prototype dialogue and document selections.
For 83 packets, equal-time records were ordered by ID instead of input
order. Six verdicts improved and eight worsened.
The original query alone scored 22/26 on documentation, 17/26 on mixed
questions, 23/26 on conflicting advice and 32/36 on exceptions. Evidence
averaged 7,981 tokens and peaked at 7,988. Leave rewrites off by default.
The 66/114 generic reader in the audit used a different retrieval and
reader protocol.

Applying the same neighborhood selection to every bank lost 62 net answers
on LongMemEval-S and 26 on LoCoMo. The final method preserves balanced
single-read packing when all speakers participate in conversations.
All 2,486 evidence packets, answers and verdicts matched the stored single-read
baseline at 8,192 bytes. The historical multi-read workflow has separate
scores. Plain Recall was verified with the pinned upstream evaluator.

Use the existing full fixtures and cached queries as described above.
Add `--expand` to the prepare command to include rewrites. Rebuild the mixed fixture
and rerun retrieval before scoring each setting. The check compares
the most recently scored setting to the 97/114 minimum and checks the other
datasets against their baselines.

    python bench/run.py precision-plain
    node bench/verify_precision.mjs plain
    python bench/evidence.py prepare
    $env:MEMO_FIXTURE = "mixed"
    go test -tags bench -run '^TestDevRetrieval$' -count=1 -timeout 40m .
    python bench/evidence.py supportbench
    $env:MEMO_FIXTURE = "dev"
    $env:MEMO_FULL = "1"
    $env:MEMO_EVIDENCE = "1"
    go test -tags bench -run '^TestDevRetrieval$' -parallel 14 -count=1 -timeout 40m .
    Remove-Item Env:MEMO_FIXTURE, Env:MEMO_FULL, Env:MEMO_EVIDENCE
    python bench/evidence.py longmemeval
    python bench/evidence.py locomo
    python bench/evidence.py check
