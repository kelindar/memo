package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	if !strings.EqualFold(e.Model, qwen) || len(e.Data) != n {
		return nil, fmt.Errorf("unexpected embeddings response: model %q, count %d", e.Model, len(e.Data))
	}
	out := make([][]float32, n)
	for _, item := range e.Data {
		i := item.Index
		if i < 0 || i >= n || out[i] != nil || len(item.Embedding) != dims {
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
	body, err := json.Marshal(map[string]any{"model": qwen, "input": texts, "encoding_format": "float"})
	if err != nil {
		return nil, err
	}
	path := filepath.Join(".locomo", fmt.Sprintf("%x.f32", sha256.Sum256(body)))
	if data, err := os.ReadFile(path); err == nil && len(data) == len(texts)*dims*4 {
		out := make([][]float32, len(texts))
		buf := bytes.NewReader(data)
		for i := range out {
			out[i] = make([]float32, dims)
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
	body, err = json.Marshal(map[string]any{"model": qwen, "input": texts, "encoding_format": "float", "provider": price.provider()})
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
	out, err := result.ordered(len(texts))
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
