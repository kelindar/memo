# memo

Memo stores original messages in a single [kelindar/table](https://github.com/kelindar/table) table. It embeds sentences, groups related sentences within each message and derives a searchable message vector from those chunks. Recording needs only an embedder. You can retrieve evidence locally after embedding the query, or give Memo a generator to answer questions.

**Status** · Go 1.27 prototype. Use one writer per bank. The host owns the store, provider credentials and access control.

[Specification](SPEC.md) · [Go API](SPEC.md#go-api) · [Benchmark results](BENCHMARKS.md)

## Usage

Pass a `table.Embedder` with `EmbedText(ctx, text)`, such as a provider from `kelindar/search`. Memo uses `EmbedBatch` when available. For callbacks use `memo.EmbedBatchFunc(embed)`. Only `Answer` requires `Config.Generator`, which also accepts `memo.GenerateFunc(generate)`.

```go
bank, err := memo.Open(ctx, store, "support", memo.Config{
    Embedder: embedder,
    Dims: 4096,
})
if err != nil {
    return err
}
if err := bank.Record(ctx, stream, messages); err != nil {
    return err
}
evidence, err := bank.Context(ctx, question, 8<<10)
if err != nil {
    return err
}
fmt.Println(evidence)
```

To ask Memo to answer, supply a generator and call `bank.Answer(ctx, question, 8<<10)`. Zero defaults to 8 KiB of UTF-8 evidence, including dates and speaker names. The question, reader instructions and output are outside this limit. Each query embeds once with a Qwen-style retrieval instruction. Supply an embedder that accepts that text directly. The host supplies credentials and enforces spending limits. Use one embedding model per bank. Table validates dimensions. Switching to a different model of the same size requires a new bank too.

Set `Dims` to the provider's output width. Use a model whose leading dimensions work for retrieval. Memo uses up to 512 dimensions for both the VECTOR8 message vector and the Q4 chunk vectors. Each row holds the original text, one VECTOR8 search vector and one BLOB of compact chunk vectors. Use a fresh table for this schema. Earlier banks need to be reindexed from their original messages.

Use one stream per conversation session. Page boundaries do not affect embeddings. Retrieval combines message, chunk and keyword rankings, favors named speakers and related turns, and uses the best matching chunk for lower-ranked results. After the first three hits, messages longer than one-sixteenth of the evidence budget also use their best chunk, regardless of speaker. See [storage and recovery](SPEC.md#storage-and-recovery) for retries and the row format.

`Recall` returns one original message per result.

## Answer accuracy

The [8 KiB packing comparison](BENCHMARKS.md#role-independent-packing-at-8-kib) scored **431/500 (86.2%)** on LongMemEval-S and **1,610/1,986 (81.07%)** on text-only LoCoMo, including adversarial questions. The 5,882 original messages produced 17,111 sentence embedding inputs and 11,012 stored chunks. No generator or Decisions calls were needed during ingestion.

```sh
go run ./cmd/locomo -focus-trial library -trial-batch 0 -mode focused -kib 8 -read -openai -n 0 -budget 0
```

This command requires the dataset and model cache. The following experiments use historical benchmark implementations, including the runner's default episode comparison.

The [controlled comparison](BENCHMARKS.md#controlled-representation-comparison) tests three ways to retrieve conversation history at 4, 8, 16 and 36 KiB using the same reader and judge. Independently indexed turns reached 80.82% at 36 KiB with no LLM calls on writes. An experimental Luna Decisions review of 16 KiB episode-source answers matched the 36 KiB score while using 20% fewer reader evidence bytes on average across retries.

The [source-message experiment](BENCHMARKS.md#source-messages) scored **1,611/1,986 (81.1%)** on the complete text-only LoCoMo set, including adversarial questions. It retrieves episodes through Table and reads their original messages in time order with a 36 KiB ceiling. It scored 1,209/1,540 (78.5%) on standard questions. The experiment uses a different reader prompt and standalone grading. The default 4 KiB benchmark remains unchanged.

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
