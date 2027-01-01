# Retrieval and evaluation audit

This audit records earlier protocols and reproduction commands from
revision `fbfb403`. See [the Go harness](README.md) for the current
single-bank evaluation.

The original SupportBench run used two additional document searches and
a support-specific answer prompt. Its result describes that workflow.
The historical ablation used the original question for both collections
and a generic answer prompt. See the [full results](../README.md#benchmarks)
for the current single-bank evaluation.

## Retrieved evidence

Counts use o200k_base over the exact serialized evidence supplied to the reader.
They include dates, speaker names, document headings and the account register
where applicable. They exclude the request, instructions, search planning,
answers and judge prompts. P95 uses nearest rank.

| Dataset | Questions | Mean | P95 | Maximum |
|---|---:|---:|---:|---:|
| SupportBench, original | 114 | 7,971.20 | 7,980 | 7,980 |
| SupportBench, no expansion | 114 | 7,970.41 | 7,980 | 7,980 |
| LongMemEval-S | 500 | 1,757.98 | 1,875 | 2,796 |
| LoCoMo | 1,986 | 1,971.53 | 2,117 | 2,284 |
| BEAM 1M | 700 | 1,837.13 | 2,315 | 3,642 |
| BEAM 10M | 200 | 1,861.83 | 2,240 | 2,802 |

The single-collection path caps evidence at 8,192 **bytes**. The multi-source
formatter uses a shared 8,000 **token** ceiling. That difference explains much
of the discrepancy in actual usage. All runs stayed below 8,000 tokens.

## SupportBench

| Setup | Docs only | Both | Conflicts | Exceptions | Overall |
|---|---:|---:|---:|---:|---:|
| Original | 20/26 | 19/26 | 24/26 | 32/36 | 95/114 |
| Original question, original reader | 21/26 | 16/26 | 19/26 | 29/36 | 85/114 |
| Original question, generic reader | 21/26 | 13/26 | 19/26 | 13/36 | 66/114 |

Removing expansion with the same reader gained six and lost sixteen. Changing
to the generic reader on those same packets then gained seven and lost 26.
The generic run gained seven and lost 36 relative to the original. It retained
the supplied agent context, approved exceptions, document and history sources,
packing, model and judge. The runner no longer generates extra searches or fuses
document rankings. The generic answer prompt is shared across all questions.
The 114 questions also served as development data. This comparison has no
independent SupportBench holdout.

### Thirteen original misses across the two requested slices

These diagnoses use the packed text and judge reasons. They are judgments about
likely causes. Seeing a cited page does not guarantee the relevant passage was
packed. Six other misses belong to conflicts and exceptions.

| Question ID | Likely cause | Finding |
|---|---|---|
| docs-encryption-quota | Reader | The packet included the pre-v25 35% overhead. The answer omitted it. |
| docs-federation-perms-c | Passage cut | The returned p.49 passage stopped before the permission choices. The answer invented finer controls beyond Can edit. |
| docs-memcache-warning-d | Reader | The answer covered optional caching but omitted that enabling a local cache clears the warning. |
| docs-flow-log-f | Retrieval | The p.199 workflow logging passage and flow.log were absent. The answer sent the user to nextcloud.log. |
| docs-file-locking-f | Reader | The packet included both database load and memcache.locking. The answer left both out. |
| docs-skip-update-f | Reader | The setting and section were present. The reply focused on Linux and notifications and missed the per-machine nextcloud.cfg instruction. |
| both-deleted-folder | Mixed | The reader calculated 46 days and saw the 30-day policy. It hedged about deletion and missed backup recovery. The packet lacked the backup detail. |
| both-disabled-link | Dialogue context | The packet said Chidi disabled “his account” without clearly tying the affected link to Femi. The reader assigned ownership to Chidi. |
| both-federated-timeout | Retrieval | The packet lacked p.285 and davstorage.request_timeout. The answer missed the 30-second default and configuration fix. |
| both-new-buyer-access-d | Likely judge error | The register names Amara. She says she shared the folder. The answer addresses her as “you” and correctly gives immediate access. The judge treated “you” as another person. |
| both-label-icons-e | Reader | preview_max_scale_factor appeared in the packet. The answer explained enlargement but omitted the setting. |
| both-briefing-chat-e | Reader | The packet mentioned printed checklists in the vans. The answer missed that fallback. |
| both-appapi-f | Reader | An alternate passage explained why dependent apps disappear. The answer missed the consequence of re-enabling AppAPI. |

All original grades remain unchanged.

## PrecisionMemBench

The original audit found three empty lists in session-drift-noise-10-turns-implicit-redis.
Pinned facts are tracked separately. These are the fixture's zero-based turn IDs.

| Turn | Expected relevant belief | Full rank | Chunk similarity | Result |
|---|---|---:|---:|---|
| 1 | b-kubernetes-entity | 1 | 0.45952 | Miss below the 0.5 minimum |
| 8 | b-composition-inheritance | 2 | 0.53815 | Miss because the score distribution had no qualifying gap |
| 9 | Empty | — | 0.36262 best candidate | Correct abstention |

Turn 8 had a 0.54930 top distractor. Both misses were in the eligible records
and the hybrid ranking. The original run passed 7/12 session turns, with
0.111 drift on the nine nonempty results.

Recall now checks for a query term unique to one record before returning
an empty result. This recovered turns 1 and 8 and kept turn 9 empty.
The full rerun passed 9/12 session turns, with 0.091 drift across all
11 nonempty results. Pinned facts are excluded from that calculation.

## BEAM judge

The evaluator and SQLite cache are local. The judge runs on OpenAI Chat
Completions using gpt-6-luna, Flex tier. The cache namespace is
openai/gpt-6-luna. The [published context window](https://developers.openai.com/api/docs/models/gpt-6-luna)
is 1,050,000 tokens. The runner limits completion to 4,096 tokens and rejects
direct requests above 64,000 serialized bytes. It sends the rubric item and
answer, or a pair of events for ordering. It never sends a million-token
conversation to the judge.

All 6,949 unique 1M prompts and 1,828 unique 10M prompts matched the complete
model-and-prompt SHA-256 cache keys. The longest reconstructed user strings
were 1,676 and 1,159 tokens respectively. Across 201 rubric batch logs there
were zero truncation mentions. Historical logs did not retain per-request
provider input counts, finish reasons or resolved snapshot IDs. Local prompt
integrity is verified. Provider-side zero truncations and exact dated snapshots
cannot be certified retrospectively.

### Independent hosted calibration

The [fixed slice](calibration_ids.json) spans all 35 BEAM 1M conversations,
with five questions per ability. The SHA-256 ordering in calibrate.py depends
only on IDs. The same frozen answers and 524 unique criterion or event-pair
prompts went to [GPT-6.1 Terra](https://developers.openai.com/api/docs/models/gpt-6.1-terra)
(gpt-6.1-terra, OpenAI Flex, low reasoning). The Luna side came entirely from
cache and reproduced every original slice score.

| Metric | Value |
|---|---:|
| Luna mean | 48.62% |
| Terra mean | 48.14% |
| Mean absolute difference | 4.90 percentage points |
| Identical question scores | 36/50 (72%) |
| Agreement at score ≥ 0.5 | 46/50 (92%) |
| Cohen’s kappa at that cutoff | 0.84 |

Both judges were above or at the cutoff for 23 questions and below it for 23.
The 0.5 cutoff is diagnostic only. BEAM reports a mean graded score.
The four cutoff disagreements follow, with scores rounded to two decimals.

| Question | Luna | Terra |
|---|---:|---:|
| 1M/22/abstention/1 | 0.00 | 0.50 |
| 1M/28/contradiction_resolution/1 | 0.50 | 0.38 |
| 1M/6/contradiction_resolution/0 | 0.50 | 0.25 |
| 1M/11/event_ordering/1 | 0.57 | 0.46 |

This measures agreement between two OpenAI models. It does not establish
human agreement or validate extrapolation to the 10M split. Terra cost
$0.133826 across 44 batches. The support control and generic ablation cost
$0.078287 and $0.063026 respectively. No audit batch exceeded $0.020.

## Performance and isolation

One warm local run on Windows used the first full LoCoMo conversation with
at least 100 questions, a real Table over mock S3 and preloaded Qwen3 512d
vectors. The following timings exclude provider calls, SQLite vector loading,
generation, grading and remote object-store latency. Reads consumed the full
iterator and bypassed the benchmark ranking cache.

| Operation | Samples | P50 | P95 |
|---|---:|---:|---:|
| Recall | 199 | 1.503 ms | 2.507 ms |
| Context, 8,192 bytes | 199 | 2.000 ms | 2.511 ms |
| Record acknowledgment to completed first ranking, populated bank | 50 | 1.535 ms | 2.044 ms |

Record ingested 419 messages in 19 session writes in about 40 ms, or 10,412
messages/s. All 100 writes appeared in the first full ranking. No polling delay
was needed. The measured interval includes read execution. The initially empty
bank had sub-clock-resolution median and p95, with a 0.674 ms maximum.

Two named banks in one store received 50 pairs of identical IDs, stream names
and synthetic matching vectors with distinct tenant text. No foreign canaries
appeared in 100 rankings, 100 Recall iterations or 200 Context calls. Three
queries filtered the new message in Recall and eleven omitted it in Context.
Visibility and selection are distinct. Banks are the tested boundary. Stream
names alone do not isolate tenants. This test does not establish authentication,
storage ACLs, cross-process replication lag or remote durability.

## Cross-language retrieval

We indexed all 240 paragraphs in each of four languages from
[Google DeepMind XQuAD](https://github.com/google-deepmind/xquad/tree/7d30520c717524000f0d9d2f9c10a069acd9d285).
Each of the 1,190 aligned questions in each language searched the three
other languages. A hit means the corresponding paragraph ranked in the
first ten distinct results before abstention. This measures retrieval only.

| Query language ↓ / corpus → | English | Chinese | Arabic | Russian |
|---|---:|---:|---:|---:|
| English | — | 1,187 | 1,188 | 1,189 |
| Chinese | 1,187 | — | 1,185 | 1,187 |
| Arabic | 1,180 | 1,176 | — | 1,179 |
| Russian | 1,188 | 1,182 | 1,184 | — |

Each cell is out of 1,190. Across all twelve directions, Recall@10 was
**14,212/14,280 (99.52%)**. Translations share questions and paragraphs,
so the comparisons are correlated.

Each paragraph has the same speaker label. The earlier dialogue ranking
at `dceb9a7` promoted adjacent paragraphs and scored 90.36%. Disabling
neighbor promotion alone scored 95.39%. Keeping the original hybrid order
when no stream contains a dialogue scored 99.52%. All runs searched the
same 240 paragraphs per language using the same cached embeddings.

## Reproduction

With the pinned XQuAD checkout in `.locomo/xquad` and the Qwen3 vectors in
[the local cache](README.md#caches-and-spending), run

    go test -tags bench -run '^TestXQuAD$' -count=1 -v .

The earlier audit used archived fixtures and scripts from the Python harness.
