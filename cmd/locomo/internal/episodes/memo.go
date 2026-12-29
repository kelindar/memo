// Package episodes preserves the original LoCoMo comparison baseline.
package episodes

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/kelindar/memo"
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

type Message = memo.Message
type Episode = memo.Episode
type Generator = memo.Generator
type GenerateFunc = memo.GenerateFunc
type EmbedBatchFunc = memo.EmbedBatchFunc
type Config = memo.Config

type batchEmbedder interface {
	EmbedBatch(context.Context, []string) ([][]float32, error)
}

type source struct {
	ID      string
	At      time.Time
	Digest  string
	Speaker string `json:",omitempty"`
	Text    string `json:",omitempty"`
}

// Open binds one dedicated table. The caller retains ownership of store.
func Open(ctx context.Context, store *table.Store, name string, cfg Config) (*Bank, error) {
	if store == nil || strings.TrimSpace(name) == "" || cfg.Generator == nil || cfg.Embedder == nil || cfg.Dims <= 0 {
		return nil, errors.New("memo: invalid bank configuration")
	}
	rows, err := store.Open(ctx, name, table.Schema{
		"stream":     "TEXT",
		"cue":        "TEXT",
		"narrative":  "TEXT",
		"started_at": "DATETIME",
		"ended_at":   "DATETIME",
		"sources":    "JSON",
		"embedding":  fmt.Sprintf("VECTOR8(%d)", cfg.Dims),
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
		var norm float64
		for _, x := range v {
			norm += float64(x) * float64(x)
		}
		if len(v) != b.cfg.Dims || norm == 0 || math.IsInf(norm, 0) || math.IsNaN(norm) {
			return nil, errors.New("memo: invalid embedding")
		}
	}
	return vectors, ctx.Err()
}

// Recall embeds query on iteration and yields owned episodes nearest first.
// Break to stop decoding. A failure yields one final zero episode and error.
func (b *Bank) Recall(ctx context.Context, query string) iter.Seq2[Episode, error] {
	return func(yield func(Episode, error) bool) {
		if strings.TrimSpace(query) == "" {
			yield(Episode{}, errors.New("memo: empty query"))
			return
		}
		vectors, err := b.embed(ctx, []string{query})
		if err != nil {
			yield(Episode{}, err)
			return
		}
		for match, err := range b.rows.Find(ctx, "embedding", vectors[0]) {
			if err != nil {
				yield(Episode{}, err)
				return
			}
			if isMessage(match.Row.ID()) {
				continue
			}
			e, err := readEpisode(match.Row)
			if err != nil {
				yield(Episode{}, err)
				return
			}
			if !yield(e, nil) {
				return
			}
		}
	}
}

func readEpisode(row table.Row) (Episode, error) {
	var e Episode
	e.ID = row.ID()
	e.Cue, _ = row.Get[string]("cue")
	e.Narrative, _ = row.Get[string]("narrative")
	stream, _ := row.Get[string]("stream")
	e.Start, _ = row.Get[time.Time]("started_at")
	e.End, _ = row.Get[time.Time]("ended_at")
	sources, _ := row.Get[[]source]("sources")
	if len(sources) == 0 || e.Cue == "" || e.Narrative == "" || stream == "" || e.Start.IsZero() || e.End.Before(e.Start) {
		return Episode{}, fmt.Errorf("memo: invalid episode %s", e.ID)
	}
	e.Sources = make([]string, len(sources))
	for i, s := range sources {
		e.Sources[i] = s.ID
		if s.Text != "" {
			e.Messages = append(e.Messages, Message{ID: s.ID, At: s.At, Speaker: s.Speaker, Text: s.Text})
		}
	}
	return e, nil
}

func (b *Bank) save(ctx context.Context, stream string, g group, sources []source, vector []float32) error {
	_, receipt := b.rows.Write(ctx, "", func(row *table.Row) error {
		for k, v := range map[string]any{
			"stream":     stream,
			"cue":        g.Cue,
			"narrative":  g.Narrative,
			"started_at": sources[0].At,
			"ended_at":   sources[len(sources)-1].At,
			"sources":    sources,
			"embedding":  vector,
		} {
			if err := row.Set(k, v); err != nil {
				return fmt.Errorf("set %s: %w", k, err)
			}
		}
		return nil
	})
	if err := receipt.Wait(); err != nil {
		b.needsFlush = true
		return fmt.Errorf("save episode: %w", err)
	}
	return nil
}
