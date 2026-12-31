<p align="center">
  <img width="300" height="100" src=".github/logo.png" border="0" alt="kelindar/memo">
  <br>
  <img src="https://img.shields.io/github/go-mod/go-version/kelindar/memo" alt="Go version">
  <a href="https://pkg.go.dev/github.com/kelindar/memo"><img src="https://pkg.go.dev/badge/github.com/kelindar/memo.svg" alt="Go reference"></a>
</p>

## Conversation memory for Go

`memo` stores conversations in a single [S3-backed table](https://github.com/kelindar/table).
It keeps every message verbatim. Give it an embedder to record and search
conversations, or add a generator to answer questions about them.

## Features

- **[Embedding-only writes](#quick-start)** group related sentences within each
  message. Recording needs no language model for summaries or fact extraction.
- **[Hybrid search](#retrieval)** combines message vectors, sentence groups
  and keyword matches. Each result includes the original message and its ID.
- **[Bounded context](#retrieval)** fits evidence into a byte budget, including
  speaker names and dates.
- **[Optional answers](#answering-questions)** can revisit nearby turns or
  search for missing evidence when the first reading needs a second look.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/architecture-dark.svg">
    <img src=".github/architecture.svg" width="900" alt="Record stores Mira’s invoice preference and its vectors in one row. Recall searches the text and vectors to find her original message.">
  </picture>
</p>

## Quick Start

Requires Go 1.27 or later.

```sh
go get github.com/kelindar/memo
```

Import `github.com/kelindar/memo` and `github.com/kelindar/table`. Pass your
application's context and a `table.Embedder` that implements `EmbedText`.
This example uses an existing S3 bucket and a 512-dimensional embedder.

```go
store, err := table.New("s3://my-bucket/conversations")
if err != nil {
    return err
}
defer store.Close(ctx)

bank, err := memo.Open(ctx, store, "support", memo.Config{
    Embedder: embedder,
    Dims:     512,
})
if err != nil {
    return err
}

err = bank.Record(ctx, "session-1", []memo.Message{
    {ID: "m1", At: time.Now(), Speaker: "Mira", Text: "Please send my invoices as PDFs."},
})
if err != nil {
    return err
}
```

Use one stream per conversation and a unique, immutable message ID across
the bank. After a partial write, retry the same page. Use one writer per
bank and enforce access control in your application.

## Retrieval

`Recall` returns original messages in hybrid rank order. It can return no
matches when the strongest chunk scores are weak or blend into the rest.

```go
question := "How does Mira want to receive invoices?"
for hit, err := range bank.Recall(ctx, question) {
    if err != nil {
        return err
    }
    fmt.Println(hit.ID, hit.Narrative)
}
```

If you already maintain a catalog of names and aliases, `bank.Lookup(ctx,
question, names)` searches the full ranking for explicit mentions.
Pass a `map[string][]string` keyed by message ID.

For your own reader, `Context` packs evidence from the full ranking.
It can excerpt long messages to make room for other turns.

```go
evidence, err := bank.Context(ctx, question, 8<<10)
if err != nil {
    return err
}
fmt.Println(evidence)
```

All three methods embed the question once and search locally. Ranking
scans the bank, so processing time grows with the number of messages.

## Answering questions

Set `Config.Generator` when opening the bank. It accepts a `GenerateText`
implementation or a `memo.GenerateFunc` callback that returns JSON.

```go
answer, err := bank.Answer(ctx, question, 8<<10)
if err != nil {
    return err
}
fmt.Println(answer)
```

Use `bank.AnswerAt(ctx, question, at, 8<<10)` for questions relative to a
specific date. Memo uses the calendar date in the supplied time zone.

A zero byte limit defaults to 8 KiB **per reading**. Evidence includes
dates, speakers and any draft. The question, instructions and output are
extra. One answer can use up to four generation calls and three query
embeddings. See [answer routing](SPEC.md#answer-routing).

## Storage

Each message occupies one row with its stream, speaker, timestamp, text,
a Q8 message vector (`VECTOR8`) and Q4 chunk vectors (`BLOB`). Memo derives
the message vector from the chunks. It uses up to the first 512 dimensions
of each embedding. Set `Dims` to the provider's actual output width.

Use the same model throughout a bank. To change models or upgrade an older
schema, reindex the original messages into a fresh bank. Memo uses
`EmbedBatch` when available and accepts `memo.EmbedBatchFunc` for callbacks.
See [storage and recovery](SPEC.md#storage-and-recovery).

## Benchmarks

| Benchmark | Cases | Metric | Score |
|---|---:|---|---:|
| [SupportBench · generic reader](bench/AUDIT.md#supportbench) | 114 | Accuracy | 57.89% |
| [PrecisionMemBench · plain Recall](bench/AUDIT.md#precisionmembench) | 89 | Pass rate | 76.40% |
| [LoCoMo · overall](bench/DEV.md#original-full-results) | 1,986 | Accuracy | 80.56% |
| [LoCoMo · standard](bench/DEV.md#original-full-results) | 1,540 | Accuracy | 77.79% |
| [LongMemEval-S](bench/DEV.md#original-full-results) | 500 | Accuracy | 87.40% |
| [BEAM · 1M](bench/AUDIT.md#beam-judge) | 700 | Mean rubric score | 55.04% |
| [BEAM · 10M](bench/AUDIT.md#beam-judge) | 200 | Mean rubric score | 42.57% |
| [XQuAD · cross-language](bench/AUDIT.md#cross-language-retrieval) | 1,440 | Recall@10 | 91.67% |

## Performance

`Record` ingested **10,412 messages/s** across 19 session writes in a
[warm local run](bench/AUDIT.md#performance-and-isolation) with 419 LoCoMo messages.
The test used Table over mock S3 on Windows with preloaded 512-dimensional
Qwen3 embeddings. Timings exclude model calls and remote storage latency.

| Operation | Samples | Median | P95 |
|---|---:|---:|---:|
| `Recall` | 199 | 1.50 ms | 2.51 ms |
| `Context` · 8 KiB | 199 | 2.00 ms | 2.51 ms |
| `Record` return to first completed ranking | 50 | 1.54 ms | 2.04 ms |
