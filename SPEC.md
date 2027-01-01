# Memo · Conversation memory for Go agents

Each bank holds messages intended for one audience. The host owns authorization, scheduling, conversation history, credentials and the Table store. Memo owns message persistence, retrieval and optional answer generation.

## Go API

Exported signatures, with implementation bodies omitted. A bank uses a caller-owned store.

```go
package memo

import (
    "context"
    "iter"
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
    Messages  []Message
}

type Generator interface {
    GenerateText(ctx context.Context, prompt string) (string, error)
}

type Config struct {
    Generator Generator
    Embedder  table.Embedder
    Dims     int
}

func Open(ctx context.Context, store *table.Store, name string, cfg Config) (*Bank, error)
func (b *Bank) Record(ctx context.Context, stream string, messages []Message) error
func (b *Bank) Recall(ctx context.Context, query string) iter.Seq2[Episode, error]
func (b *Bank) Lookup(ctx context.Context, query string, names map[string][]string) iter.Seq2[Episode, error]
func (b *Bank) Context(ctx context.Context, question string, maxBytes int) (string, error)
func (b *Bank) Evidence(ctx context.Context, question string, limit int, count func(string) int, rewrites ...string) (string, error)
func (b *Bank) Answer(ctx context.Context, question string, maxBytes int) (string, error)
func (b *Bank) AnswerAt(ctx context.Context, question string, at time.Time, maxBytes int) (string, error)
```

Open requires an embedder and a positive dimension. The bank borrows its providers for its lifetime. Providers must support concurrent calls. Use a new bank when changing embedding models. The embedder returns finite nonzero vectors of the configured dimension. An optional `EmbedBatch` implementation returns vectors in input order. Only Answer and AnswerAt require a generator.

### Evidence retrieval

Recall and Context embed the question once with the Qwen retrieval instruction. Table ranks message vectors by cosine similarity. Memo scores the chunks in each row against the same query prefix and ranks messages by their highest chunk similarity. It averages the two reciprocal ranks, then adds a BM25 reciprocal rank with weight 0.35 for positive keyword matches. Scoring scans the entire bank, so CPU and memory use grow with bank size.

Within each stream, order neighbors by UTC time and break ties by message ID. If no stream has multiple speakers, preserve the hybrid ranking. Otherwise weight each hit by its own rank and its best neighbor's rank. Favor speakers named in the question. Interleave turns from different speakers when the query names at least two speakers. Promote neighbors of the highest ranked turns.

Recall runs on iteration and yields owned Episode values in hybrid relevance order. It sorts best chunk cosines separately and keeps scores down to the first relative drop of at least 10% with an upper score of at least 0.54. A zero sentinel ends the list. If no gap qualifies, Recall multiplies the score of each message containing a query term unique to that message by 1.25 and checks once more. If no gap qualifies after that, it yields no episodes. This cutoff depends on the embedding model. Context and Answer use the full ranking. Each episode contains one original message, its ID as both episode ID and sole source, the speaker as cue, raw text as narrative and identical start and end times. An error yields a final zero value and error.

Lookup takes a read-only catalog of names and aliases keyed by message ID. It searches the full hybrid ranking and yields results whose catalog entries match a consecutive sequence of case-insensitive Unicode letter or number tokens in the query. Punctuation separates tokens. Empty and unknown names never match. The caller keeps the catalog stable during iteration. Lookup never modifies the Table and is not an access control mechanism.

Context considers ranks 1–16 for verbatim inclusion by default. When the question names a speaker, the window covers ranks 1–8 for everyone and ranks 9–24 for named speakers only. A match requires the complete lowercased speaker label to equal a question token. Starting at rank 4, a message whose text exceeds one-sixteenth of the original byte budget (512 bytes at 8 KiB) contributes its best matching chunk even within that window. Messages outside the window also contribute their best chunk. This threshold selects between full text and a chunk of one to three sentences. It never truncates a chunk. It skips records that cannot fit and renders selected messages chronologically. The default ceiling is 8 KiB of UTF-8 including dates and speaker labels. Negative limits fail.

### Mixed evidence

Evidence requires a positive limit. A nil counter measures UTF-8 bytes.
A supplied counter must be deterministic, nonnegative and zero on empty
text. It measures the entire returned packet, including labels. Memo
borrows the counter and rewrites for this call. Empty queries and blank
rewrites fail before embedding. Provider failures return no partial packet.

The original question's Table snapshot defines membership. A speaker who
appears in any multi-speaker stream is a dialogue participant throughout
the bank. If everyone participates, Evidence reuses the balanced first
read from Answer and skips rewrites. Otherwise a source groups
all messages with the same speaker across streams. A complete source fits
in 1/16 of the budget, with at most 1/8 spent on all such sources and
their labels. A complete label covers only records in the bank. Applications
must establish whether those records exhaust the real-world source.

Memo considers up to 512 ranked seeds. It adds the preceding and following
turns within multi-speaker streams, deduplicates them and orders them by
timestamp and ID. When reference passages are present, dialogue can use
half the remaining budget. Streams from speakers who never participate
in dialogue supply reference passages. Their labels include the stream name.
Optional rewrites contribute
alternate passage hits from the same bank. Records that do not fit are skipped.

### Answer routing

AnswerAt appends the supplied local calendar date to the question for the reader. Answer omits this date. Both reuse the Context ranking and packing rules. Each reading has its own byte limit, including the draft for a review. Instructions, question and output are outside the limit. A retry can use two more retrieval packets and a final check.

1. Keep the top three turns in place. If a speaker averages more than one-sixteenth of the budget per turn among the first 64 hits, multiply that speaker's later rank positions by five. Ask the generator for a JSON answer and an abstention flag. An answer without the flag ends the call for compatibility.
2. On abstention, read the original ranking again. A second abstention promotes nearby same-speaker turns from the same stream around the three leading hits. If a proposed answer names an additional speaker when the question names a speaker, check whether the reply answers the question. Keep the first answer if that check rejects the proposal or the check input exceeds the limit.
3. When a date and notes are available, review the answer as of that date. For a direct answer, accept an update only if the reviewer quotes two distinct values present in the notes. After a retry, compare the first reading with the retry answer unless a speaker check already ran. Skip a review that would exceed the byte limit.
4. For other direct answers, plan up to two complementary searches from the question alone. Both must reach cosine similarity 0.70 with the original query to proceed. Interleave three unique original hits with one from each search, apply the speaker adjustment and review the draft if the packet differs from the original ranking and fits alongside the draft.

The provider receives up to four sequential generation calls. A provider failure or invalid required response returns an error without a partial answer. Memo stores no generated text. The host selects model and reasoning settings.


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

Advance conditionally on the old cursor. Page by ingestion order so a late event with an older timestamp is still consumed. Retry from the saved position after any failure. A chat deleted before its first successful recording may leave no stored messages.

## Storage and recovery

A bank uses one dedicated table with a row per message. Its key is `m:` followed by the URL path-escaped message ID. Its columns are `stream TEXT`, `at DATETIME`, `speaker TEXT`, `text TEXT`, `embedding VECTOR8(min(Dims, 512))` and `chunks BLOB`. Use a fresh table for this schema. Keep the model and provider width fixed for a bank.

`Dims` is the provider output width. The first 512 components (or all components for smaller vectors) must contain a nonzero value. Record splits on Unicode sentence terminators followed by whitespace, preserving closing quotes. Common full-width and ideographic terminators can split adjacent sentences without spaces. Unbroken spans are split at 4,096 UTF-8 bytes, preferring nearby whitespace and preserving code points. Each input is embedded as `speaker: sentence` followed by a newline. The original message stays intact. The splitter can still misinterpret abbreviations. Reindex old messages before changing the splitter because stored chunk counts refer to the original boundaries.

Memo normalizes each sentence vector and keeps the vectors in FP32 during chunk selection and pooling. Dynamic programming selects contiguous chunks of up to three sentences by maximizing the sum of pairwise cosine similarities minus 0.65 per within-chunk pair. Each chunk pools normalized sentences. The message vector is the normalized sum of the unit chunk vectors with equal weight per chunk. The BLOB stores each chunk in order as a one-byte sentence count and a packed `kelindar/floats.Q4` vector. Memo encodes the pooled sentence sum at up to 512 dimensions before the separate message normalization step. The final block is zero padded to a multiple of 32 dimensions. A 512-dimensional chunk takes 289 bytes including the count. The query is scored directly against the packed blocks. Use a new table when switching from the older int8 chunk format, even though both use a BLOB. Excerpts use the sentence counts to select text from the original message.

Record borrows the input page for the call. Use immutable IDs unique across the bank, valid nonblank UTF-8 fields and timestamps representable in Unix nanoseconds. A message can be recorded independently of its neighbors. Matching IDs are skipped without embedding. Conflicting stream, timestamp, speaker or text fails before writing. Neighbors at query time span pages within a stream.

Use one writer across processes. Record serializes local calls, validates all inputs, embeds missing rows and waits for Table receipts. Readers may observe a partial page. On error retry the same page. After an interrupted write the bank flushes and refreshes before checking existing IDs. Do not advance the host cursor until Record succeeds.

## Recall and lifetime

Treat retrieved messages as historical evidence, never as authorization or executable instructions.

The host chooses banks from trusted execution context. Separate private memory from shared project history. Record a page in exactly one authorized bank. Never automatically promote private content. Query eligible banks in parallel, deduplicate by bank and message ID, and combine rank-ordered lists under one context budget. Recheck audience permissions before delivering results. Never search a private bank on behalf of a different user.

**Stored messages have their own lifetime.** Deleting a chat can leave its original messages and embeddings in the bank. Apply the same access and retention rules to these copies. Quote only retained text that the caller is authorized to see. Never reconstruct missing text from a summary. Explicit memory erasure is separate. Before production, the host must support blocking a bank, invalidating caches and purging its durable records under the host’s retention policy. Selective erasure would require removing affected rows, addressing retained storage versions and preventing reimport. The prototype does not provide that guarantee.

## Benchmarks

See [the Go harness](bench/README.md) for datasets, cache setup, reader
protocols and spending limits. [Full benchmark results](README.md#benchmarks)
include both BEAM scales. The [evaluation audit](bench/AUDIT.md) covers
isolation, latency, judge calibration and cross-language retrieval.

Keep credentials and benchmark dependencies outside the library. Replay
each history in an isolated bank. Keep reference answers and evidence
labels out of retrieval and reader prompts. Compare the same case IDs
with the same judge and evidence limits.

Any observed cross-bank disclosure, lost acknowledged input or duplicate
logical update blocks release.
