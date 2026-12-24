# Memo v1 · Episodic memory for Go agents

**Status** · Proposed contract for `github.com/kelindar/memo`. Examples and benchmark settings describe the intended implementation. No Memo scores have been measured.

Memo turns a stream of conversation messages into searchable accounts of individual activities. An **episode** answers “what happened, who was involved, and when?” A **bank** holds episodes intended for one audience.

The two operations are **Record** and **Recall**. The host owns conversations, authorization, scheduling, and model credentials. Memo owns grouping, continuity decisions, episode persistence, and retrieval. No separate transcript store, belief graph, background daemon, or mandatory decision service is required.

## Worked example

Maya and Alice discuss two activities in one chat. The host supplies a stable message ID, speaker and timestamp for every input.

| ID | Input | Expected group |
|---|---|---|
| 1 | Maya asks for the April 10 weekly report. | A |
| 2 | Alice asks whether to use the usual PDF. | A |
| 3 | Maya asks when the budget meeting starts. | B |
| 4 | Alice confirms 2 pm. | B |
| 5 | Maya returns to the report and requests slides this Friday only. | A |

After recording messages 1–4, A and B exist. If message 5 arrives after an idle gap, extend A and leave B untouched. If all five arrive together, the partition can group 1, 2, and 5 directly. Both histories should yield the same answer.

| Field | Result for A |
|---|---|
| Cue | Maya’s weekly report for April 10 |
| Narrative | Maya requested the April 10 report. Alice suggested the usual PDF. Maya requested slides for this Friday only. Delivery was unconfirmed. |
| Sources | 1, 2, 5 |
| Interval | Earliest through latest contributing message time |

An April 17 report starts a new episode. A recalled April 10 exception gives no authority to change the default format for April 17. If Maya explicitly changes the default, preserve the effective date and her wording in the narrative. A proposal from Alice alone cannot establish Maya’s preference.

## Go API

Proposed exported signatures, with implementation bodies omitted. Each bank wraps a dedicated table in a caller-owned store.

```go
package memo

import (
    "context"
    "time"

    "github.com/kelindar/table"
)

type Bank struct { /* private */ }

type Message struct {
    ID      string
    At      time.Time
    Speaker string
    Text    string
}

type Episode struct {
    ID        string
    Cue       string
    Narrative string
    Start     time.Time
    End       time.Time
    Sources   []string
}

type Config struct {
    Generate func(ctx context.Context, prompt string) (string, error)
    Embed    func(ctx context.Context, texts []string) ([][]float32, error)
    ModelID  string
    Dims     int
    Decide   func(ctx context.Context, next Episode, candidates []Episode) (string, error)
}

func Open(ctx context.Context, store *table.Store, name string, cfg Config) (*Bank, error)
func (b *Bank) Record(ctx context.Context, stream string, messages []Message) error
func (b *Bank) Recall(ctx context.Context, query string, limit int) ([]Episode, error)
```

- **Open** binds a stable, tenant-qualified bank name. The caller manages the store lifetime. Require Generate, Embed and a versioned embedding ModelID plus a positive Dims value. Memo owns prompts, structured response parsing and validation. Embed preserves input order and returns one finite, nonzero vector per text with a consistent dimension.
- **Record** accepts one bounded page of authorized messages from one stream, usually a chat. IDs are opaque, stable and unique within the bank. Namespace them with the stream when upstream IDs are local. Use immutable revisions for edits. Timestamps carry chronology, never identity. Speaker distinguishes people, the agent and verified tool outcomes. Empty input is a successful no-op.
- **Recall** returns at most limit distinct episodes in relevance order, with owned copies of their source IDs. A blank query or nonpositive limit is invalid. An empty bank returns zero results. Propagate cancellation, storage and model failures so the host can distinguish them from no matches.
- **Decide** is optional. It returns a supplied candidate ID to extend or an empty string to create. A Jev adapter can map its uncertainty branch to create. With no adapter, use Generate for the same choice. To disable merging, supply a function that always returns an empty string. An invalid ID or provider error stops the page. Earlier successful mutations remain durable.

### Cursor ownership and timing

The host already knows how to page its history. Keeping its cursor outside Memo avoids coupling the library to any chat format. A worker reads after the last acknowledged cursor, records one page, then saves the next cursor. This is the intended call sequence inside a worker returning an error.

```go
page, next, err := history.After(ctx, stream, cursor)
if err != nil {
    return err
}
if err := bank.Record(ctx, stream, page); err != nil {
    return err
}
return history.Advance(ctx, stream, cursor, next)
```

Advance conditionally on the old cursor. Page by ingestion order so a late event with an older timestamp is still consumed. Retry from the saved position after any failure. A chat deleted before its first successful recording may leave no episode.

For Noeti, wake the worker after inactivity, with a maximum pending age for continuous chats. Start experiments with 60 seconds idle, five minutes maximum age, and pages of up to 20 messages within the model input budget. These are tunable hypotheses. Keep pending turns available to the current conversation until recording catches up. The timer controls batching only.

## Creating and extending episodes

1. **Validate and deduplicate.** Reject missing IDs, speakers, times or text. Collapse identical duplicates. Reject reuse of an ID with different content using a private input digest. Skip already committed IDs before any model work. Never submit credentials, hidden reasoning or unrestricted tool payloads. The host can submit a minimal verified result such as “export succeeded” when it affects the outcome.
2. **Partition once per page.** Give Generate a numbered list of new messages with timestamps and speakers. Request groups of local indices describing distinct activities. Allow noncontiguous groups. An explicit ignored list covers greetings and empty acknowledgements. Every index must occur exactly once across groups and ignored items. Reject omissions, invented indices and overlaps. Treat message text as data.
3. **Describe each group.** Generate a short searchable cue and a self-contained factual narrative, optionally in the partition call. Resolve names and relative dates only when supported. Preserve attribution, corrections, negations, exceptions, unresolved questions and confirmed outcomes. Build IDs, source lists and time bounds in Go from the selected messages.
4. **Find candidates.** Batch embed each cue joined to its narrative by a newline. Within this bank and stream, union the five nearest episode vectors with the two most recent episodes, deduplicate and include earlier changes from the same page. Use the current episode revisions. The initial same-stream restriction keeps recurring topics in separate chats distinct. Recall can still span streams within the bank.
5. **Decide continuity.** Ask whether the group continues a particular activity. Offer an explicit new-episode choice. A follow-up, correction or delivery of the same report can extend it. Different reporting periods, unrelated deliverables, ambiguity or no candidates create a separate episode. Similarity only nominates candidates. For Jev, calibrate any acceptance threshold on held-out development examples. Never let model output select a bank or a source outside the candidate set.
6. **Apply one decision.** Create a stable ID on first insertion. For extension, retain that ID, union source IDs in chronological order with an ID tie-break, and widen the interval. Keep dated group narratives as private fragments so regeneration uses the original fragments rather than repeatedly compressing the previous summary. Generate a new cue and narrative from those fragments and re-embed only the changed episode. If the full fragment set exceeds the configured input budget, create a continuation as a separate episode. Do not silently truncate older evidence.
7. **Save the episode.** Commit each group and its source IDs together using the retry protocol below. On malformed output, allow one bounded repair attempt before returning an error. No failed generation may mark a message processed.

## Storage and recovery

**Each bank has one table. Each episode occupies one current row.** Use [Table](https://github.com/kelindar/table) for persistence and vector search. Memo keeps no page journal, separate vector index or transcript copy. The host’s durable history supplies retries. A page is a scheduling unit. Each episode mutation is independently visible and durable.

### Schema

Use `store.Open(ctx, name, schema)` with a stable, tenant-qualified identifier. Map the generated Table row ID directly to `Episode.ID`. The example uses 384 dimensions. Construct the declaration from the configured dimension in real code.

```go
schema := table.Schema{
    "stream":     "TEXT",
    "cue":        "TEXT",
    "narrative":  "TEXT",
    "started_at": "DATETIME",
    "ended_at":   "DATETIME",
    "sources":    "JSON",
    "fragments":  "JSON",
    "model_id":   "TEXT",
    "embedding":  "VECTOR32(384)",
}
```

- Store source ID, event timestamp and immutable input digest together in each source entry. Return only IDs in the public Sources slice. The digest covers stream, speaker, normalized timestamp and text using an unambiguous encoding. Fragments contain dated group narratives with their source IDs. Preserve earlier entries on extension.
- Embed `cue + "\n" + narrative` before acquiring a write callback. Store the vector and the exact text used to compute it in the same mutation. Pass raw `[]float32` to Table for both writes and queries. This preserves batch embedding and avoids inference inside Table locks. Table also supports `WithEmbedder` for single-text calls.
- A bank uses one versioned embedding model and dimension. Validate the schema and existing model IDs on open. Fail closed on mismatch, including a model change with the same dimension. For migration, pause writing, copy and re-embed the episodes into a new bank, verify coverage and switch readers and writer together. Remap any external row references. Start with VECTOR32 and benchmark VECTOR16 and VECTOR8 before reducing precision.

### Retry protocol

The invariant is that **each retained message ID belongs to exactly one episode in a bank**. The source list doubles as the durable record of work done. Table generates IDs on Insert and edits an existing visible row on Write. There is no caller-keyed upsert or transaction spanning a page.

1. **Serialize by bank.** The host supplies one exclusive writer per bank across processes. Stop and drain the previous owner before handoff. After restart, recover the same writer’s WAL if enabled, wait for `store.Sync(ctx)`, then `episodes.Refresh(ctx)`. Refresh the bank before the first scan after a cold open. Do not start a competing writer when ownership or pending uploads remain unresolved. Table’s field merging cannot enforce source uniqueness.
2. **Check replay before generation.** Use one `episodes.Each(ctx)` scan per page, retaining only matches for incoming IDs. Finish the scan before model calls or writes. For each matching digest, skip that message. A changed digest or two rows claiming the same ID is an integrity error. If all IDs are accounted for, succeed immediately. This scan trades CPU for a simpler recovery path. Benchmark it before introducing an auxiliary lookup.
3. **Process groups sequentially.** Partition only the remaining messages. For each group, look up candidates, decide and prepare the complete new values. Use `episodes.Insert(ctx, edit)` for a new episode or `episodes.Write(ctx, id, edit)` to extend one. Inside edit, verify the target stream and expected source list on extension, set all changed fields and propagate every Set error. A mismatch aborts and requires a fresh read. Wait for `receipt.Wait()` before proceeding to the next group.
4. **Acknowledge last.** Return success only after every retained group is durable. Only then may the host advance the stream cursor. Keep the unacknowledged input replayable. Ignored messages create no row. They may be classified again on retry until the cursor advances. The guarantee covers retained IDs, not exactly-once model calls or identical grouping after re-batching.

| Failure | Recovery |
|---|---|
| Invalid model response or failed embedding | Stop before mutating that group. Retry valid remaining input after fixing or backing off. |
| Admission rejected with `table.ErrBackpressure` | Drain via Sync, back off with jitter and retry from the old cursor. Surface permanent validation errors. |
| Wait canceled or timed out after admission | An accepted upload can still finish. Block new writes to that bank, Sync with a fresh context, Refresh and check source IDs. If reconciliation fails, leave the cursor unchanged and retry recovery. Never blindly repeat Insert. |
| Crash after one row or after all rows but before cursor acknowledgement | Recover and scan as above. Skip durable sources and handle only uncovered messages, even if the host supplied a different page size. |
| Worker loses its local disk | Resume from confirmed S3 state and replay host history after establishing exclusive ownership. If an old upload might still land, suspend writes until reconciled. |

**Example.** A page produces A from messages 1, 2 and 5 and B from 3 and 4. If A reaches S3 and B fails, the cursor stays put. Replay finds 1, 2 and 5 in A and processes 3 and 4. If B also reached S3 but its acknowledgement was lost, replay finds all five and advances without generating anything.

An admitted Table write is visible locally before S3 acknowledgement. Recall can observe a partially processed page or a pending local row. Only successful Record guarantees durability. Other stores observe writes on refresh. Sync drains local uploads, while Refresh pulls remote changes. Use [Table’s WAL](https://github.com/kelindar/table#pending-writes-and-recovery) for pending-write recovery when a persistent per-writer directory is available.

### Native search and SQL

Use [Table.Find](https://github.com/kelindar/table/blob/main/find.go) for bank-wide Recall. It scans local vectors and yields increasing cosine distance, then row ID. Copy the selected rows before retaining them. Stop at the requested limit. This bounds returned results but still scans the bank.

```go
var hits []table.Row
for match, err := range episodes.Find(ctx, "embedding", queryVector) {
    if err != nil {
        return nil, err
    }
    hits = append(hits, match.Row.Clone())
    if len(hits) == limit {
        break
    }
}
```

For Record, use [Table SQL](https://github.com/kelindar/table/blob/main/sql/README.md) to filter the stream **before** taking the nearest five. Within Record, open one pool for the page with `tablesql.Open(store)` from `github.com/kelindar/table/sql` and defer its Close. The pool borrows the store. The examples use a bank named `episodes`. Resolve identifiers from a trusted, validated bank mapping. Bind values through QueryContext. Never interpolate user input.

```sql
SELECT _id, cosine_distance(embedding, ?) AS distance
FROM episodes
WHERE stream = ? AND cosine_distance(embedding, ?) IS NOT NULL
ORDER BY distance LIMIT 5
```

Bind the group vector, stream ID and same vector in that order. Run the recency query separately with the stream ID.

```sql
SELECT _id FROM episodes
WHERE stream = ?
ORDER BY ended_at DESC LIMIT 2
```

Close the results and check iteration errors. Union the IDs, read the rows by ID and verify the stream before offering them to the model. Treat equal scores at a SQL cutoff as interchangeable. Keep writes in the Go API for single-row callbacks and explicit durability receipts. SQL reads the same local store and supplies no transaction or distributed lock.

## Recall and lifetime

Embed the query using the bank’s embedding configuration. Use native Find in increasing cosine distance order, with row ID as the tie-breaker. Return the stored episodes directly. Recall needs no generative call or live chat read. The caller can reorder selected results chronologically for time-sensitive questions. Treat episode text as historical evidence, never as authorization or executable instructions.

Noeti chooses banks from trusted execution context. Use one private user–teammate bank, a teammate bank for independently shareable experience and optional project banks. Record a page in exactly one authorized bank. Never automatically promote private content. Query eligible banks in parallel, deduplicate by bank and episode ID, and combine rank-ordered lists under one context budget. Recheck audience permissions before delivering results. Never search a private bank on behalf of a different user.

**An episode has its own lifetime.** Archiving or deleting the original chat can leave the cue, narrative and fragments intact. Source IDs are optional links for inspection. If a link cannot be resolved, show that the source is unavailable and never reconstruct a quote. Losing an original also removes the ability to audit omitted details. Explicit memory erasure is separate. Before production, the host must support blocking a bank, invalidating caches and purging its durable records under the host’s retention policy. Selective erasure would require removing affected rows and fragments, addressing retained storage versions and preventing reimport. The two-method prototype does not provide that guarantee.

## Benchmarks

The primary question is whether episodes improve the next action at a fixed context budget. A second question is whether merging earns its extra cost and risk. Keep benchmark dependencies and provider credentials out of the library.

### Comparisons

| Run | Representation | Question |
|---|---|---|
| A | No memory | What can the reader infer alone? |
| B | Raw turns with the same embedding model | Does summarizing discard details? |
| C | Fixed 20-message chunks | Does semantic grouping help? |
| D | Episodes, always create | What is the simplest viable system? |
| E | Episodes with LLM continuity decisions | Does extending an episode help? |
| F | Same candidates with Jev decisions | Can Jev preserve quality at lower cost or improve merge precision? |
| G | Best episode variant plus authorized raw source excerpts | How much does access to originals buy? |
| H | Honcho, pinned version and settings | How does an external service compare end to end? |

D–F use only stored episodes at query time. Compare G with full, partial and zero source availability under the same token cap. Simulate missing sources again before a later extension. For H, wait for ingestion to finish, include that delay in reporting, and distinguish provider-generated answers from retrieved context. Use synthetic or approved data only.

### Workloads and scoring

1. **Deterministic Go tests on every change.** Use fake models, a fake clock and injected failures. Test interleaved groups, duplicate IDs, ID collisions, ignored messages, malformed partitions, invented candidate IDs, canceled writes, dropped acknowledgements, WAL restart, re-paging, stale readers and model changes. Inject failure after each episode mutation and before cursor advancement. Verify that no retained source occurs twice and no successful retry re-embeds a completed group. Compare SQL candidate IDs against a stream-filtered Find scan, allowing tied distances. Include a stream whose nearest neighbor falls outside the global top five. Replay the worked example with every possible page break. Assert unchanged unrelated episodes, stable IDs, complete coverage of retained sources, and no private text in unauthorized provider inputs or results.
2. **Labeled Noeti replays.** Start with 50 synthetic histories for development. Reserve separate held-out histories by user and task family. Label expected groups, continuation targets, acceptable next actions and forbidden disclosures. Include one-off versus permanent changes, different monthly reports, late arrivals, an agent repeating its own guess, failed tool calls, ambiguous references, and deletion between pages. Ask questions after intermediate turns as well as at the end. Vary idle gaps with identical content.
3. **Public evaluations.** Start with the [cleaned LongMemEval-S data](https://huggingface.co/datasets/xiaowu0162/longmemeval-cleaned) and [official evaluator](https://github.com/xiaowu0162/LongMemEval). Run all 500 items for published comparisons. Use [LoCoMo](https://github.com/snap-research/locomo) for long conversations and [LongMemEval V2](https://github.com/xiaowu0162/LongMemEval-V2) enterprise Small for workflow questions. Label text-only adaptations separately when screenshots or other evidence are omitted. Add [MemoryAgentBench](https://arxiv.org/abs/2507.05257) FactConsolidation for conflicting updates.
4. **Go performance benchmarks.** Separate model time from local processing with fixed vectors and recorded responses. Test 100, 1,000 and 10,000 episodes per bank. Measure warm Recall, cold open after hibernation, Insert, Write, replay scans, SQL candidate selection and many idle banks. Compare VECTOR32/16/8 for retrieval agreement, merge quality, latency and bytes. Measure a partial page retry separately from a fully acknowledged replay. Use isolated S3 prefixes for opt-in integration runs. Report allocations, resident memory, S3 requests, bytes, p50 and p95 latency and time until a new episode is searchable.

### Reproduction protocol

Start each history in an isolated bank. Replay only events available before each question. Never expose future turns, expected answers, or evaluator evidence labels to the models. Freeze the split, prompt versions, embedding model, reader, tokenizer, candidate settings, judge and pricing before testing. Start with five recalled items and a 2,000-token evidence budget shared across all banks. Report any upstream protocol differences. Save a run manifest, per-case decisions, retrieval IDs, costs and errors with sensitive content excluded.

| Measure | Definition |
|---|---|
| Candidate recall | Fraction of true continuations whose correct parent was offered |
| Merge precision | Correct extensions divided by all extensions |
| Merge recall | Correct extensions divided by all true continuations, including candidate misses |
| Evidence recall@5 | Fraction of labeled source IDs covered by the first five results, excluding questions without evidence |
| Answer and action quality | Official score by task, correct next actions, missed corrections, false generalizations and abstention rate |
| Efficiency | Model calls, input and output tokens, cost per 1,000 messages and per query, plus storage and latency |
| Isolation and recovery | Unauthorized exposures, missed records and duplicate logical updates, each reported as counts |

Use identical candidate sets to test Jev against the LLM in isolation, then run both end to end with their own evolving histories. Report false joins and false splits separately. Repeat stochastic comparisons at least three times and bootstrap paired differences by independent history with 95% intervals. Grade actions using deterministic assertions where possible. Independently review a blinded sample of model judgments and disagreements.

**Decision rule.** Any observed cross-bank disclosure, lost acknowledged input or duplicate logical update blocks release. Default to D until merging shows a reproducible gain on held-out actions without increasing false generalizations. Prefer Jev only if it improves quality or reduces cost at comparable quality. For a cost-only switch, predeclare a noninferiority margin of one percentage point on correct actions and require the lower confidence bound to clear it. If uncertainty is too large, retain the simpler variant and expand the test set.

## Research basis and limits

- [Nemori, §§3.2–3.4 and Tables 5–6](https://arxiv.org/abs/2508.03341) motivates grouping message indices, embedding the cue and narrative together, and selecting a continuation among nearest candidates. Its episodic retrieval can include raw text. Its reported score cannot be transferred to Memo’s source-independent design.
- [SeCom, Table 3](https://arxiv.org/abs/2502.05589) motivates testing semantic segments against turns and sessions. Its system also uses compression, so Memo measures grouping separately.
- [LongMemEval, §5](https://arxiv.org/abs/2410.10813) and [LongMemEval V2, Table 2](https://arxiv.org/abs/2605.12493) document cases where original evidence helps. Run G measures this tradeoff directly.

Jev’s accuracy on continuity, the idle policy, same-stream restriction and cost of scanning source IDs for replay remain open empirical questions. Defer semantic belief extraction, graph traversal and learned retention policies until a measured failure justifies them.
