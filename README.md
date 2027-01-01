<p align="center">
  <img width="300" height="100" src=".github/logo.png" border="0" alt="kelindar/memo">
  <br>
  <img src="https://img.shields.io/github/go-mod/go-version/kelindar/memo" alt="Go version">
  <a href="https://pkg.go.dev/github.com/kelindar/memo"><img src="https://pkg.go.dev/badge/github.com/kelindar/memo.svg" alt="Go reference"></a>
</p>

## Conversation memory for Go

`memo` stores conversations and reference material in a single [S3-backed table](https://github.com/kelindar/table).
An embedder is all you need to record and search messages. Add a generator
to answer questions about them.

## Features

- **[Embedding-only writes](#quick-start)** preserve each message verbatim and embed related sentences together.
- **[Hybrid search](#retrieval)** combines vector similarity and keyword matches.
- **[Context limits](#retrieval)** let you set a byte or token budget for evidence.
- **[Question answering](#answering-questions)** uses one evidence packet and can check the answer against its notes.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/architecture-dark.svg">
    <img src=".github/architecture.svg" width="900" alt="Record stores Mira’s invoice preference and its vectors in one row. Recall searches the text and vectors to find her original message.">
  </picture>
</p>

## Benchmarks

<p align="center">
  <a href="bench/README.md#full-results">
    <img src=".github/benchmarks.svg" width="900" alt="Benchmark results with one evidence packet of 8, 16 or 32 KiB. Open the table for the results in text.">
  </a>
</p>

Tested with Qwen3 embeddings (512 dimensions) and OpenAI Luna.
[Full results and methodology](bench/README.md#full-results)

## Quick Start

Requires Go 1.27 or later.

```sh
go get github.com/kelindar/memo
```

Pass an existing S3 bucket or prefix and a [Table embedder](https://pkg.go.dev/github.com/kelindar/table#Embedder).
Memo expects 512 dimensions by default. For a different output width,
pass `memo.WithDimensions(n)` to `Open`.

```go
bank, err := memo.Open(ctx, "s3://my-bucket/support", embedder)
if err != nil {
    return err
}
defer bank.Close(ctx)

err = bank.Record(ctx, "session-1", []memo.Message{
    {ID: "m1", At: time.Now(), Speaker: "Mira", Text: "Please send my invoices as PDFs."},
})
if err != nil {
    return err
}
```

Memo opens a table named `memo` using your AWS credentials. Set `S3_ENDPOINT`
for S3-compatible storage. `bank.Close(ctx)` closes the store Memo opened.

Use one stream per conversation and a unique, immutable message ID across
the bank. After a partial write, retry the same page. Use one writer per
bank and enforce access control in your application.

### Using an existing store

With `memo.WithStore(store)`, the first string is the table name. Your
application closes the store. This example also enables `Answer` and
sets a 16 KiB evidence budget.

```go
bank, err := memo.Open(ctx, "support", embedder,
    memo.WithStore(store),
    memo.WithGenerator(generator),
    memo.WithBudget(16<<10),
)
if err != nil {
    return err
}
```

## Retrieval

`Recall` returns original messages in hybrid rank order. It can return no
matches when the strongest chunk scores are weak or blend into the rest.

```go
question := "How does Mira want to receive invoices?"
for hit, err := range bank.Recall(ctx, question) {
    if err != nil {
        return err
    }
    fmt.Println(hit.ID, hit.Text)
}
```

`Context` selects evidence for your own reader, shortening long messages
to fit the budget.

```go
evidence, err := bank.Context(ctx, question)
if err != nil {
    return err
}
fmt.Println(evidence)
```

`Context` and `Answer` use up to 8 KiB of evidence by default, including
dates and speaker labels. Set `WithBudget` or `WithTokens` at open time
or override the limit for one call.

### Mixed evidence

Use `Context` to search conversations and reference material together.
It includes nearby turns and combines overlapping passages from the same
stream. Give each reference its own stream and use a speaker label that
never appears in a conversation.

```go
// countTokens is your tokenizer's func(string) int.
text, err := bank.Context(ctx, question, memo.WithTokens(8000, countTokens))
if err != nil {
    return err
}
fmt.Println(text)
```

Use `memo.WithRewrites(phrases...)` to search for additional passages.
Each phrase adds one embedding and one search. Dialogue-only banks skip them.

Small sources can appear in full even when unrelated to the query.
[Completeness](SPEC.md#mixed-evidence) applies only to the speaker's
stored messages in this bank. Keep access scopes in separate banks.

## Answering questions

Pass `memo.WithGenerator(generator)` when opening the bank. It accepts a `GenerateText`
implementation or a `memo.GenerateFunc` callback that returns JSON.

```go
answer, err := bank.Answer(ctx, question)
if err != nil {
    return err
}
fmt.Println(answer)
```

Use `bank.Answer(ctx, question, memo.WithTime(at))` for questions relative to a
specific date. Memo uses the calendar date in the supplied time zone.

By default, each answer uses one query embedding and up to three generation
calls. Only one call sees the retrieved messages. See [answer routing](SPEC.md#answer-routing).

## Storage

Each message occupies one row with its stream, speaker, timestamp, text,
a Q8 message vector (`VECTOR8`) and Q4 chunk vectors (`BLOB`). Memo derives
the message vector by pooling chunks in FP32. It uses up to the first 512 dimensions
of each embedding.

Use the same model throughout a bank. To change models or upgrade an older
schema, reindex the original messages into a fresh bank. Memo uses
`EmbedBatch` when available and accepts `memo.EmbedBatchFunc` for callbacks.
See [storage and recovery](SPEC.md#storage-and-recovery).

## Performance

`Record` ingested **13,002 messages/s** in a [warm local test](bench/AUDIT.md#performance-and-isolation)
with 419 messages, preloaded embeddings and mock S3. Timings exclude model
calls and remote storage latency.

| Operation | Samples | Median | P95 |
|---|---:|---:|---:|
| `Recall` | 199 | 1.53 ms | 2.51 ms |
| `Context` · 8 KiB | 199 | 2.00 ms | 3.00 ms |
| `Record` return to first completed ranking | 50 | 1.53 ms | 2.07 ms |
