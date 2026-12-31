<p align="center">
  <img width="300" height="100" src=".github/logo.png" border="0" alt="kelindar/memo">
  <br>
  <img src="https://img.shields.io/github/go-mod/go-version/kelindar/memo" alt="Go version">
  <a href="https://pkg.go.dev/github.com/kelindar/memo"><img src="https://pkg.go.dev/badge/github.com/kelindar/memo.svg" alt="Go reference"></a>
</p>

## Conversation memory for Go

`memo` stores conversations and reference material in a single [S3-backed table](https://github.com/kelindar/table).
It keeps every message verbatim. Give it an embedder to record and search
conversations, or add a generator to answer questions about them.

## Features

- **[Embedding-only writes](#quick-start)** group related sentences within each
  message. Recording needs no language model for summaries or fact extraction.
- **[Hybrid search](#retrieval)** combines message vectors, sentence groups
  and keyword matches. Each result includes the original message and its ID.
- **[Bounded context](#retrieval)** fits evidence into a byte or token budget,
  including speaker names and dates.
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

### Mixed evidence

Use `Evidence` to search conversations and reference material together.
It includes nearby turns and combines overlapping passages from the same
stream. Give each reference its own stream and use a speaker label that
never appears in a conversation.

```go
// countTokens is your tokenizer's func(string) int.
text, err := bank.Evidence(ctx, question, 8000, countTokens)
if err != nil {
    return err
}
fmt.Println(text)
```

Pass `nil` to count bytes. By default, Memo searches once. You can pass
additional search phrases after the counter to retrieve more reference
passages. Each phrase adds one embedding and one search. When all speakers
participate in conversations, Memo uses the first pass of `Answer` and
skips the additional searches.

Small sources can appear in full even when unrelated to the query.
[Completeness](SPEC.md#mixed-evidence) applies only to the speaker's
stored messages in this bank. Keep access scopes in separate banks.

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
the message vector by pooling chunks in FP32. It uses up to the first 512 dimensions
of each embedding. Set `Dims` to the provider's actual output width.

Use the same model throughout a bank. To change models or upgrade an older
schema, reindex the original messages into a fresh bank. Memo uses
`EmbedBatch` when available and accepts `memo.EmbedBatchFunc` for callbacks.
See [storage and recovery](SPEC.md#storage-and-recovery).

## Benchmarks

| Benchmark | Metric | Full cases | Full score | Smoke cases | Smoke score |
|---|---|---:|---:|---:|---:|
| [SupportBench · single query](bench/README.md#supportbench) | Accuracy | 114 | 84.21% | 32 | 90.62% |
| [PrecisionMemBench · plain Recall](bench/AUDIT.md#precisionmembench) | Pass rate | 89 | 76.40%¹ | 36 | 75.00% |
| [LoCoMo · overall](bench/DEV.md#original-full-results) | Accuracy | 1,986 | 80.56%¹ | 200 | 81.00% |
| [LoCoMo · standard](bench/DEV.md#original-full-results) | Accuracy | 1,540 | 77.79%¹ | 154 | 78.57% |
| [LongMemEval-S](bench/DEV.md#original-full-results) | Accuracy | 500 | 87.40%¹ | 130 | 91.54% |
| [BEAM · 1M](bench/AUDIT.md#beam-judge) | Mean rubric score | 700 | 55.04%¹ | 60 | 54.42% |
| [BEAM · 10M](bench/AUDIT.md#beam-judge) | Mean rubric score | 200 | 43.74% | 60 | 41.48% |
| [XQuAD · cross-language](bench/AUDIT.md#cross-language-retrieval) | Recall@10 | 1,440 | 91.67%¹ | — | — |

¹ Earlier full runs. We reran all smoke samples and the full SupportBench
and BEAM 10M suites with FP32 pooling. BEAM 10M fell from 42.16% to 41.48%
on the sample and rose from 42.57% to 43.74% on the full suite.

SupportBench used one bank per account, one query and an 8,000-token
evidence budget. LoCoMo, LongMemEval-S and BEAM used one 8 KiB packet
per question. The overall LoCoMo sample includes the standard questions.

Run `go run ./cmd/bench` for the [stratified smoke test](bench/README.md#smoke-test).
It covers all five memory benchmarks, including both BEAM scales, and
uses cached embeddings, answers and judgments by default.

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
