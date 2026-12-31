package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"
)

const qwen = "qwen/qwen3-embedding-8b"
const instruction = "Instruct: Given a question about a conversation, retrieve passages that provide evidence to answer it.\nQuery: "

type embeddings struct {
	Model string
	Data  []struct {
		Index     int
		Embedding []float32
	}
	Usage struct {
		Cost   *float64
		Tokens int `json:"prompt_tokens"`
	}
}

func (e embeddings) ordered(n int) ([][]float32, error) {
	return e.vectors(n, dims)
}

func (e embeddings) vectors(n, width int) ([][]float32, error) {
	if !strings.EqualFold(e.Model, qwen) || len(e.Data) != n {
		return nil, fmt.Errorf("unexpected embeddings response: model %q, count %d", e.Model, len(e.Data))
	}
	out := make([][]float32, n)
	for _, item := range e.Data {
		i := item.Index
		if i < 0 || i >= n || out[i] != nil || len(item.Embedding) != width {
			return nil, errors.New("invalid embedding index or dimension")
		}
		var norm float64
		for _, x := range item.Embedding {
			norm += float64(x) * float64(x)
		}
		if norm == 0 || math.IsInf(norm, 0) || math.IsNaN(norm) {
			return nil, errors.New("invalid embedding values")
		}
		out[i] = item.Embedding
	}
	return out, nil
}

func (r *router) batch(ctx context.Context, texts []string) ([][]float32, error) {
	return r.qwenBatch(ctx, texts, dims)
}

func (r *router) qwenBatch(ctx context.Context, texts []string, width int) ([][]float32, error) {
	params := map[string]any{"model": qwen, "input": texts, "encoding_format": "float"}
	if width != dims {
		params["dimensions"] = width
	}
	body, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(".locomo", fmt.Sprintf("%x.f32", sha256.Sum256(body)))
	if data, err := os.ReadFile(path); err == nil && len(data) == len(texts)*width*4 {
		out := make([][]float32, len(texts))
		buf := bytes.NewReader(data)
		for i := range out {
			out[i] = make([]float32, width)
			if err := binary.Read(buf, binary.LittleEndian, out[i]); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	if r.key == "" {
		return nil, errors.New("uncached embeddings require OPENROUTER")
	}
	// Keep the original cache key independent of routing limits.
	price := rates{100, 0}
	if width != dims {
		price.input = 15
	}
	params["provider"] = price.provider()
	body, err = json.Marshal(params)
	if err != nil {
		return nil, err
	}
	var result embeddings
	if err := r.post(ctx, "embeddings", body, &result, price.reserve(len(body), 0), &result.Usage.Cost); err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.batches++
	r.tokens += result.Usage.Tokens
	r.embeddingCost += *result.Usage.Cost
	r.mu.Unlock()
	out, err := result.vectors(len(texts), width)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	for _, v := range out {
		if err := binary.Write(&buf, binary.LittleEndian, v); err != nil {
			return nil, err
		}
	}
	return out, os.WriteFile(path, buf.Bytes(), 0600)
}

// One sequential benchmark worker per conversation. Prime questions and
// baseline documents in batches, then serve the same vectors during scoring.
func (r *router) semantic(cache map[string][]float32) embedder {
	if cache == nil {
		cache = map[string][]float32{}
	}
	return func(ctx context.Context, texts []string) ([][]float32, error) {
		var missing []string
		for _, s := range texts {
			if cache[s] == nil {
				missing = append(missing, s)
			}
		}
		for batch := range slices.Chunk(missing, 32) {
			vectors, err := r.batch(ctx, batch)
			if err != nil {
				return nil, err
			}
			for i, v := range vectors {
				cache[batch[i]] = v
			}
		}
		out := make([][]float32, len(texts))
		for i, s := range texts {
			out[i] = cache[s]
		}
		return out, ctx.Err()
	}
}

// Per-input keys let repeated retrieval experiments change batching and order.
func (r *router) benchVectors(ctx context.Context, texts []string) (map[string][]float32, error) {
	const width = 512
	if _, err := responses.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS vectors (key BLOB PRIMARY KEY, value BLOB NOT NULL) WITHOUT ROWID"); err != nil {
		return nil, err
	}
	key := func(s string) []byte {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s/%d/%s", qwen, width, s)))
		return sum[:]
	}
	out := map[string][]float32{}
	var missing []string
	for _, s := range texts {
		if _, ok := out[s]; ok {
			continue
		}
		var data []byte
		err := responses.QueryRowContext(ctx, "SELECT value FROM vectors WHERE key=?", key(s)).Scan(&data)
		if errors.Is(err, sql.ErrNoRows) {
			missing = append(missing, s)
			out[s] = nil
			continue
		}
		if err != nil {
			return nil, err
		}
		if len(data) != 4*width {
			return nil, errors.New("invalid cached vector")
		}
		v := make([]float32, width)
		if err = binary.Read(bytes.NewReader(data), binary.LittleEndian, v); err != nil {
			return nil, err
		}
		out[s] = v
	}
	for batch := range slices.Chunk(missing, 128) {
		vectors, err := r.qwenBatch(ctx, batch, width)
		if err != nil {
			return nil, err
		}
		if err := saveVectors(ctx, batch, vectors, key); err != nil {
			return nil, err
		}
		for i, v := range vectors {
			out[batch[i]] = v
		}
	}
	return out, nil
}

// Live trials reuse the immutable corpus cache. New search strings use
// per-text keys so query planning can change independently of batching.
func (r *router) liveEmbed(warm map[string][]float32) embedder {
	return func(ctx context.Context, texts []string) ([][]float32, error) {
		out := make([][]float32, len(texts))
		var missing []string
		for i, s := range texts {
			if v := warm[s]; len(v) >= 512 {
				out[i] = v[:512]
			} else {
				missing = append(missing, s)
			}
		}
		if len(missing) > 0 {
			vectors, err := r.benchVectors(ctx, missing)
			if err != nil {
				return nil, err
			}
			for i, s := range texts {
				if out[i] == nil {
					out[i] = vectors[s]
				}
			}
		}
		return out, ctx.Err()
	}
}

// Commit each response together so a large ingestion can resume by content.
func saveVectors(ctx context.Context, batch []string, vectors [][]float32, key func(string) []byte) error {
	tx, err := responses.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, "INSERT OR IGNORE INTO vectors(key,value) VALUES(?,?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i, v := range vectors {
		var buf bytes.Buffer
		if err := binary.Write(&buf, binary.LittleEndian, v); err != nil {
			return err
		}
		if _, err := stmt.ExecContext(ctx, key(batch[i]), buf.Bytes()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Input is a disjoint batch of the missing strings from an offline trace.
func (r *router) fillEmbeddings(ctx context.Context, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var texts []string
	if err = json.Unmarshal(data, &texts); err != nil {
		return err
	}
	g, work := errgroup.WithContext(ctx)
	g.SetLimit(16)
	for start := 0; start < len(texts) && work.Err() == nil; {
		end, size := start, 0
		for end < len(texts) && end-start < 128 && (start == end || size+len(texts[end]) <= 26000) {
			size += len(texts[end])
			end++
		}
		chunk := texts[start:end]
		g.Go(func() error { _, err := r.benchVectors(work, chunk); return err })
		start = end
	}
	return g.Wait()
}
