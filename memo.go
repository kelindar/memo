// Package memo records conversations as searchable messages in a caller-owned Table store.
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
	cfg        Config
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

// Episode is an owned snapshot of one matching message.
type Episode struct {
	ID, Cue, Narrative string
	Start, End         time.Time
	Sources            []string
	Messages           []Message `json:",omitempty"`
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

// Config borrows providers for the bank's lifetime. They must support
// concurrent calls. Use a new bank when changing embedding models.
// EmbedBatch, when available, returns vectors in input order.
type Config struct {
	Generator Generator // Optional. Only Answer and AnswerAt use it.
	Embedder  table.Embedder
	Dims      int // Provider output width. Search uses up to the first 512 dimensions.
}

// Open binds one dedicated table. The caller retains ownership of store.
func Open(ctx context.Context, store *table.Store, name string, cfg Config) (*Bank, error) {
	if store == nil || strings.TrimSpace(name) == "" || cfg.Embedder == nil || cfg.Dims <= 0 {
		return nil, errors.New("memo: invalid bank configuration")
	}
	rows, err := store.Open(ctx, name, table.Schema{
		"stream":    "TEXT",
		"speaker":   "TEXT",
		"text":      "TEXT",
		"at":        "DATETIME",
		"embedding": fmt.Sprintf("VECTOR8(%d)", min(cfg.Dims, messageDims)),
		"chunks":    "BLOB",
	})
	if err != nil {
		return nil, fmt.Errorf("open bank: %w", err)
	}
	b := &Bank{store: store, rows: rows, cfg: cfg, needsFlush: true}
	if err := b.recover(ctx); err != nil {
		return nil, err
	}
	return b, nil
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
	if batch, ok := b.cfg.Embedder.(batchEmbedder); ok && len(texts) > 1 {
		vectors, err = batch.EmbedBatch(ctx, texts)
	} else {
		vectors = make([][]float32, len(texts))
		for i, text := range texts {
			if err = ctx.Err(); err != nil {
				return nil, err
			}
			vectors[i], err = b.cfg.Embedder.EmbedText(ctx, text)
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
		if len(v) != b.cfg.Dims || !nonzero {
			return nil, errors.New("memo: invalid embedding")
		}
	}
	return vectors, ctx.Err()
}

// Recall yields a leading group of strong semantic matches in hybrid order.
// It can return no matches. Context and Answer retain the full ranking for
// assembling evidence. Retrieval starts when iteration begins.
func (b *Bank) Recall(ctx context.Context, query string) iter.Seq2[Episode, error] {
	return b.episodes(ctx, query, nil)
}

// Lookup yields only messages named explicitly in query, in hybrid order.
// names maps message IDs to names and aliases. It is borrowed read-only during
// iteration. Each name must match consecutive case-insensitive letter or number
// tokens. A missing name never matches. Use Recall for implicit references.
func (b *Bank) Lookup(ctx context.Context, query string, names map[string][]string) iter.Seq2[Episode, error] {
	words := terms(query)
	return b.episodes(ctx, query, func(h candidate) bool { return mentions(words, names[h.message.ID]) })
}

func (b *Bank) episodes(ctx context.Context, query string, filter func(candidate) bool) iter.Seq2[Episode, error] {
	return func(yield func(Episode, error) bool) {
		hits, err := b.rank(ctx, query)
		if err != nil {
			yield(Episode{}, err)
			return
		}
		keep := filter
		if keep == nil {
			threshold := recallCutoff(hits)
			keep = func(h candidate) bool { return h.chunkScore >= threshold }
		}
		for _, h := range hits {
			if err := ctx.Err(); err != nil {
				yield(Episode{}, err)
				return
			}
			if !keep(h) {
				continue
			}
			m := h.message
			if !yield(Episode{ID: m.ID, Cue: m.Speaker, Narrative: m.Text, Start: m.At, End: m.At, Sources: []string{m.ID}, Messages: []Message{m}}, nil) {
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

func mentions(words, names []string) bool {
	for _, name := range names {
		phrase := terms(name)
		if len(phrase) == 0 {
			continue
		}
		for i := 0; i+len(phrase) <= len(words); i++ {
			if slices.Equal(words[i:i+len(phrase)], phrase) {
				return true
			}
		}
	}
	return false
}
