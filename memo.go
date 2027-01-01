// Package memo records conversations as searchable messages in a Table store.
package memo

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kelindar/table"
)

// Bank serializes Record calls. Use one writer per bank across all processes.
type Bank struct {
	store      *table.Store
	rows       *table.Table
	embedder   table.Embedder
	defaults   options
	mu         sync.Mutex
	needsFlush bool
}

// Message IDs must be immutable and unique across streams in a bank.
type Message struct {
	ID      string
	At      time.Time
	Speaker string
	Text    string
}

// Generator returns a JSON response to a text prompt.
type Generator interface {
	GenerateText(context.Context, string) (string, error)
}

// GenerateFunc adapts a generation function to Generator.
type GenerateFunc func(context.Context, string) (string, error)

func (f GenerateFunc) GenerateText(ctx context.Context, prompt string) (string, error) {
	return f(ctx, prompt)
}

// EmbedBatchFunc adapts an ordered batch function to table.Embedder.
type EmbedBatchFunc func(context.Context, []string) ([][]float32, error)

func (f EmbedBatchFunc) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	return f(ctx, texts)
}

func (f EmbedBatchFunc) EmbedText(ctx context.Context, text string) ([]float32, error) {
	vectors, err := f(ctx, []string{text})
	if err != nil {
		return nil, err
	}
	if len(vectors) != 1 {
		return nil, errors.New("memo: wrong embedding count")
	}
	return vectors[0], nil
}

// Embedders such as kelindar/search providers can handle a whole page at once.
type batchEmbedder interface {
	EmbedBatch(context.Context, []string) ([][]float32, error)
}

// Open opens the memo table at an existing s3://bucket[/prefix]. WithStore
// makes location a table name in a borrowed store instead. Call Close when done.
// Providers are borrowed and must support concurrent calls. The embedder must
// return 512 dimensions unless WithDimensions overrides the width. EmbedBatch
// must preserve input order. Use a new bank for a new embedding model.
func Open(ctx context.Context, location string, embedder table.Embedder, opts ...Option) (*Bank, error) {
	if strings.TrimSpace(location) == "" || embedder == nil {
		return nil, errors.New("memo: invalid bank configuration")
	}
	cfg, err := configure(options{Limit: 8192, Dimensions: messageDims}, opts)
	if err != nil {
		return nil, err
	}
	if !cfg.At.IsZero() || len(cfg.Rewrites) > 0 {
		return nil, errors.New("memo: supply date and rewrites per query")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	store, name := cfg.Store, location
	if store == nil {
		store, err = table.New(location)
		if err != nil {
			return nil, fmt.Errorf("open store: %w", err)
		}
		name = "memo"
	}
	b := &Bank{store: store, embedder: embedder, defaults: cfg, needsFlush: true}
	rows, err := store.Open(ctx, name, table.Schema{
		"stream":    "TEXT",
		"speaker":   "TEXT",
		"text":      "TEXT",
		"at":        "DATETIME",
		"embedding": fmt.Sprintf("VECTOR8(%d)", min(cfg.Dimensions, messageDims)),
		"chunks":    "BLOB",
	})
	if err == nil {
		b.rows = rows
		err = b.recover(ctx)
	}
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open bank: %w", err), b.Close(ctx))
	}
	return b, nil
}

// Close releases an S3 store opened by Open. It does nothing for a borrowed store.
// Finish bank operations first. A timed-out Close can be retried.
func (b *Bank) Close(ctx context.Context) error {
	if b.defaults.Store != nil {
		return nil
	}
	return b.store.Close(ctx)
}

// An interrupted Wait can leave a locally visible write queued for upload.
func (b *Bank) recover(ctx context.Context) error {
	if !b.needsFlush {
		return ctx.Err()
	}
	if err := b.store.Flush(ctx); err != nil {
		return fmt.Errorf("flush bank: %w", err)
	}
	if err := b.rows.Refresh(ctx); err != nil {
		return fmt.Errorf("refresh bank: %w", err)
	}
	b.needsFlush = false
	return nil
}

func (b *Bank) embed(ctx context.Context, texts []string) ([][]float32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var vectors [][]float32
	var err error
	if batch, ok := b.embedder.(batchEmbedder); ok && len(texts) > 1 {
		vectors, err = batch.EmbedBatch(ctx, texts)
	} else {
		vectors = make([][]float32, len(texts))
		for i, text := range texts {
			if err = ctx.Err(); err != nil {
				return nil, err
			}
			vectors[i], err = b.embedder.EmbedText(ctx, text)
			if err != nil {
				break
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("embed: %w", err)
	}
	if len(vectors) != len(texts) {
		return nil, errors.New("memo: wrong embedding count")
	}
	for _, v := range vectors {
		nonzero := false
		for i, x := range v {
			if math.IsInf(float64(x), 0) || math.IsNaN(float64(x)) {
				return nil, errors.New("memo: invalid embedding")
			}
			if i < messageDims && x != 0 {
				nonzero = true
			}
		}
		if len(v) != b.defaults.Dimensions || !nonzero {
			return nil, errors.New("memo: invalid embedding")
		}
	}
	return vectors, ctx.Err()
}

// Recall yields a leading group of strong semantic matches in hybrid order.
// It can return no matches. Context and Answer retain the full ranking for
// assembling evidence. Retrieval starts when iteration begins.
func (b *Bank) Recall(ctx context.Context, query string) iter.Seq2[Message, error] {
	return func(yield func(Message, error) bool) {
		hits, err := b.rank(ctx, query)
		if err != nil {
			yield(Message{}, err)
			return
		}
		threshold := recallCutoff(hits)
		for _, h := range hits {
			if err := ctx.Err(); err != nil {
				yield(Message{}, err)
				return
			}
			if h.chunkScore >= threshold && !yield(h.message, nil) {
				return
			}
		}
	}
}

// Only reconsider abstentions. A query term found in exactly one record
// can corroborate a weaker semantic match, but cannot qualify on its own.
func recallCutoff(hits []candidate) float64 {
	if cutoff := recallThreshold(hits); !math.IsInf(cutoff, 1) {
		return cutoff
	}
	for i := range hits {
		if hits[i].uniqueTerm {
			hits[i].chunkScore *= 1.25
		}
	}
	return recallThreshold(hits)
}

// Stop at the first 10% drop among strong matches. If there is no
// separation from the low-scoring tail, abstain instead of guessing a count.
func recallThreshold(hits []candidate) float64 {
	scores := make([]float64, len(hits)+1)
	for i, h := range hits {
		scores[i+1] = h.chunkScore
	}
	slices.Sort(scores)
	for i := len(scores) - 1; i > 0 && scores[i] >= .54; i-- {
		if scores[i-1] <= .9*scores[i] {
			return scores[i]
		}
	}
	return math.Inf(1)
}
