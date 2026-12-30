<p align="center">
  <strong>kelindar/memo</strong><br>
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

Results from the full cached suite with Qwen3 Embedding 8B and Luna Flex.
The question-answering runs allow 8 KiB of evidence per reading.
PrecisionMemBench scores retrieved IDs without a generator or alias catalog.

| Benchmark | Correct | Accuracy | Target |
|---|---:|---:|---:|
| [SupportBench](BENCHMARKS.md#supportbench-at-8-kib) | 87 / 114 | 76.32% | 80% |
| [PrecisionMemBench · plain Recall](BENCHMARKS.md#content-only-precisionmembench) | 68 / 89 | 76.40% | 70% |
| [LoCoMo · overall](BENCHMARKS.md#library-routing-at-8-kib) | 1,610 / 1,986 | 81.07% | 81% |
| [LoCoMo · standard](BENCHMARKS.md#library-routing-at-8-kib) | 1,233 / 1,540 | 80.06% | 80% |
| [LongMemEval-S](BENCHMARKS.md#library-routing-at-8-kib) | 450 / 500 | 90.00% | 90% |

These are in-sample results. SupportBench combines Memo customer history
with a separate search index over the product documentation and an approved policy register in the
benchmark runner. It needs five more correct answers to reach 80%.

Follow the [harness setup](bench/README.md) to prepare the datasets and
cache. Run `python bench/run.py all` to replay without spending. It exits
nonzero if any target is missed. See [benchmark history](BENCHMARKS.md)
for previous architectures and retrieval experiments.
