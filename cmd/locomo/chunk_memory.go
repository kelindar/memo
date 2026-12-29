package main

import (
	"context"
	"time"

	"github.com/kelindar/memo"
	"github.com/kelindar/table"
)

func chunkMemories(ctx context.Context, store *table.Store, name string, embed embedder, messages []memo.Message) (*table.Table, int, error) {
	var docs []passage
	var texts []string
	for _, m := range messages {
		for _, part := range sentences(m.Text) {
			docs = append(docs, passage{m, part})
			texts = append(texts, m.Speaker+": "+part+"\n")
		}
	}
	vectors, err := embed(ctx, texts)
	if err != nil {
		return nil, 0, err
	}
	chunks, pooled := semanticChunks(docs, vectors)
	entries := make([]memoryEpisode, len(chunks))
	texts = texts[:len(chunks)]
	for i, p := range chunks {
		// Preserve sentence order for chunks from the same turn. LoCoMo dates
		// have minute precision and use nanoseconds for transcript ordering.
		entries[i].at = p.msg.At.Truncate(time.Second).Add(time.Duration(i))
		texts[i] = p.msg.Speaker + ": " + p.child
	}
	rows, err := writeMemories(ctx, store, name, entries, texts, pooled)
	return rows, len(chunks), err
}

// Each seed contributes its closest distinct match from another session.
// Restrict links to the query's top 200 so the pair stays on topic.
func fuseChunks(hits []candidate, vectors [][]float32) {
	seeds := min(12, len(vectors))
	if seeds == len(vectors) {
		return
	}
	used := make([]bool, len(vectors))
	paired := make([]candidate, 0, len(vectors))
	for i, h := range hits[:seeds] {
		paired = append(paired, h)
		best, score := -1, 0.0
		for j := seeds; j < len(vectors); j++ {
			other := hits[j].message
			if used[j] || other.At.Unix() == h.message.At.Unix() || other.Text == h.message.Text {
				continue
			}
			if sim := cosine(vectors[i], vectors[j]); sim > score {
				best, score = j, sim
			}
		}
		if best >= 0 {
			used[best] = true
			paired = append(paired, hits[best])
		}
	}
	for j := seeds; j < len(vectors); j++ {
		if !used[j] {
			paired = append(paired, hits[j])
		}
	}
	copy(hits, paired)
}
