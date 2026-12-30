package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kelindar/floats"
	"github.com/kelindar/memo"
	"github.com/kelindar/table"
)

func (r *router) spanUnits(ctx context.Context, s sample, store *table.Store, name string, turns []passage, variant string) (*unitIndex, error) {
	u, err := r.semanticUnits(ctx, store, name, s.ID, turns, "raw-next-unit-message")
	if err != nil {
		return nil, err
	}
	u.sentences, err = r.indexSentences(ctx, s, false)
	if err != nil {
		return nil, err
	}
	inputs, stored := 0, 0
	for at, vs := range u.sentences {
		inputs += len(vs)
		if variant == "raw-next-unit-partition" {
			u.sentences[at] = partitionSpans(vs)
		}
		stored += len(u.sentences[at])
	}
	fmt.Printf("%s sentenceInputs=%d storedSpans=%d\n", s.ID, inputs, stored)
	return u, nil
}

func (v *sentenceVector) unit() []float32 {
	return v.prefix(len(v.values))
}
func (v *sentenceVector) prefix(n int) []float32 {
	x := make([]float32, n)
	for i, b := range v.values[:n] {
		x[i] = float32(b) * v.peaks[i/256]
	}
	return normalized(x[:])
}

func spanText(vs []sentenceVector) string {
	var b strings.Builder
	for i, v := range vs {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(v.text)
	}
	return b.String()
}

// Maximize total within-span pairwise cosine above a fixed background.
// Each prefix keeps its best boundary, so a strong later pair can beat an early merge.
func partitionSpans(vs []sentenceVector) []sentenceVector {
	return encodeSpans(vs, "")
}

func encodeSpans(vs []sentenceVector, variant string) []sentenceVector {
	x := make([][]float32, len(vs))
	best := make([]float64, len(vs)+1)
	start := make([]int, len(best))
	for i := range vs {
		x[i] = vs[i].prefix(512)
		best[i+1], start[i+1] = best[i], i
		score := 0.
		for j := i - 1; j >= 0 && i-j < 3; j-- {
			for k := j + 1; k <= i; k++ {
				score += cosine(x[j], x[k]) - 0.65
			}
			if best[j]+score > best[i+1] {
				best[i+1], start[i+1] = best[j]+score, j
			}
		}
	}
	var out []sentenceVector
	for end := len(vs); end > 0; end = start[end] {
		j := start[end]
		var sum [512]float32
		for _, vec := range x[j:end] {
			for k, f := range vec {
				sum[k] += f
			}
		}
		v := quantize(sum[:])
		// Encode the original span sum independently so the message vector stays fixed.
		switch variant {
		case "raw-next-unit-q4-256":
			v.q4 = floats.NewQ4(sum[:256])
		case "raw-next-unit-q8-256":
			v.q8 = floats.NewQ8(sum[:256])
		case "raw-next-unit-q4-m1024", "raw-next-unit-q4-m2048", "raw-next-unit-q4-m4096":
			// Pool the same sentence ranges at full width. Keep the Q4 bytes fixed.
			wide := make([]float32, len(vs[j].values))
			for k := j; k < end; k++ {
				for d, f := range vs[k].unit() {
					wide[d] += f
				}
			}
			v = quantizeWidth(wide)
			v.q4 = floats.NewQ4(sum[:])
		case "raw-next-unit-q4-512":
			v.q4 = floats.NewQ4(sum[:])
		case "raw-next-unit-q8-512":
			v.q8 = floats.NewQ8(sum[:])
		}
		v.text = spanText(vs[j:end])
		out = append(out, v)
	}
	slices.Reverse(out)
	return out
}

// Score contiguous spans of one to three sentences without storing windows.
func bestWindow(vs []sentenceVector, q []float32) (float64, string) {
	score := -2.
	lo, hi := 0, 0
	var sums [3][512]float32
	for i := range vs {
		x := vs[i].unit()
		clear(sums[i%3][:])
		for j := i; j >= 0 && i-j < 3; j-- {
			sum := sums[j%3][:]
			for k, f := range x {
				sum[k] += f
			}
			if s := cosine(q, sum); s > score {
				score, lo, hi = s, j, i+1
			}
		}
	}
	return score, spanText(vs[lo:hi])
}

// Keep the parent search width fixed. Derive it before dropping the second
// quantization block so the compact trial changes only secondary retrieval.
func chunkParent(chunks []sentenceVector) []float32 {
	sum := make([]float32, len(chunks[0].values))
	for i := range chunks {
		for j, x := range chunks[i].unit() {
			sum[j] += x
		}
	}
	return normalized(sum[:])
}

func topicChange(vs []sentenceVector) bool {
	if len(vs) < 3 {
		return false
	}
	prev := vs[0].unit()
	for i := 1; i < len(vs); i++ {
		next := vs[i].unit()
		if cosine(prev, next) < 0.65 {
			return true
		}
		prev = next
	}
	return false
}

func (r *router) compactSpans(ctx context.Context, s sample, store *table.Store, name string, turns []passage, variant string) (*unitIndex, error) {
	derive := strings.HasPrefix(variant, "raw-next-unit-q") || variant == "raw-next-unit-derived" || variant == "raw-next-unit-derived-small"
	small := variant == "raw-next-unit-small" || variant == "raw-next-unit-derived-small"
	selective := variant == "raw-next-unit-long"
	var docs []passage
	for _, t := range turns {
		parts := sentences(t.msg.Text)
		if selective && len(parts) < 3 {
			continue
		}
		for _, part := range parts {
			docs = append(docs, passage{t.msg, part})
		}
	}
	width := 512
	switch variant {
	case "raw-next-unit-q4-m1024":
		width = 1024
	case "raw-next-unit-q4-m2048":
		width = 2048
	case "raw-next-unit-q4-m4096":
		width = 4096
	}
	index, err := r.embedWidth(ctx, docs, width)
	if err != nil {
		return nil, err
	}
	u := &unitIndex{groups: map[time.Time][]memo.Message{}, width: width, sentences: index}
	texts := make([]string, len(turns))
	entries := make([]memoryEpisode, len(turns))
	vectors := make([][]float32, len(turns))
	size, stored, payload := 0, 0, 0
	for i, t := range turns {
		at := t.msg.At
		u.groups[at] = []memo.Message{t.msg}
		entries[i].at = at
		texts[i] = t.msg.Speaker + ": " + t.msg.Text
		size += len(texts[i])
		vs := index[at]
		if selective && !topicChange(vs) {
			delete(index, at)
			continue
		}
		if len(vs) == 0 {
			return nil, fmt.Errorf("missing sentences for %s", t.msg.ID)
		}
		chunks := encodeSpans(vs, variant)
		if derive {
			vectors[i] = chunkParent(chunks)
		}
		for j := range chunks {
			v := &chunks[j]
			if v.q4.Len()+v.q8.Len() > 0 {
				v.values = nil
				v.peaks = nil
				payload += len(v.q4.Bytes()) + len(v.q8.Bytes())
			} else if small {
				v.values = slices.Clone(v.values[:256])
				v.peaks = slices.Clone(v.peaks[:1])
			}
			payload += len(v.values) + 4*len(v.peaks)
		}
		index[at] = chunks
		stored += len(chunks)
	}
	inputs := len(docs)
	if !derive {
		raw, err := r.semantic(nil)(ctx, texts)
		if err != nil {
			return nil, err
		}
		for i, v := range raw {
			vectors[i] = normalized(v[:512])
		}
		inputs += len(raw)
	}
	u.rows, err = writeSized(ctx, store, name, entries, texts, vectors, u.width)
	if err != nil {
		return nil, err
	}
	fmt.Printf("%s messages=%d text=%d inputs=%d spans=%d spanBytes=%d splitCandidates=%d messageWidth=%d\n", s.ID, len(turns), size, inputs, stored, payload, len(index), width)
	return u, nil
}
