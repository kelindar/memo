package main

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/kelindar/floats"
)

// Sentence vectors are temporary and keyed to the original turn within one history.
type sentenceIndex map[time.Time][]sentenceVector

type sentenceVector struct {
	text   string
	peaks  []float32
	values []int8
	q4     floats.Q4
	q8     floats.Q8
}

func (r *router) indexSentences(ctx context.Context, s sample, gate bool) (sentenceIndex, error) {
	docs, err := passages(s, true)
	if err != nil {
		return nil, err
	}
	if gate {
		total := len(docs)
		var refused int
		docs, refused, err = r.remember(ctx, docs)
		if err != nil {
			return nil, err
		}
		fmt.Printf("%s sentence gate: kept=%d total=%d refused=%d\n", s.ID, len(docs), total, refused)
	}
	return r.embedSentences(ctx, docs)
}

func (r *router) embedSentences(ctx context.Context, docs []passage) (sentenceIndex, error) {
	return r.embedWidth(ctx, docs, 512)
}
func (r *router) embedWidth(ctx context.Context, docs []passage, width int) (sentenceIndex, error) {
	texts := make([]string, len(docs))
	for i, d := range docs {
		texts[i] = d.msg.Speaker + ": " + d.child + "\n"
	}
	vectors, err := r.semantic(nil)(ctx, texts)
	if err != nil {
		return nil, err
	}
	if len(vectors) != len(docs) {
		return nil, fmt.Errorf("got %d vectors for %d sentences", len(vectors), len(docs))
	}
	index := sentenceIndex{}
	for i, d := range docs {
		if len(vectors[i]) < width {
			return nil, fmt.Errorf("short sentence vector at %d", i)
		}
		v := quantizeWidth(vectors[i][:width])
		v.text = d.child
		index[d.msg.At] = append(index[d.msg.At], v)
	}
	return index, nil
}

func quantize(vector []float32) sentenceVector {
	return quantizeWidth(vector[:512])
}
func quantizeWidth(vector []float32) sentenceVector {
	v := sentenceVector{peaks: make([]float32, len(vector)/256), values: make([]int8, len(vector))}
	// Match the offline probe's two independently scaled 256-dimensional blocks.
	for j, x := range vector {
		v.peaks[j/256] = max(v.peaks[j/256], x, -x)
	}
	for j, x := range vector {
		if peak := v.peaks[j/256]; peak > 0 {
			v.values[j] = int8(math.Round(float64(x) * 127 / float64(peak)))
		}
	}
	return v
}

func (v *sentenceVector) similarity(query []float32) float64 {
	if n := v.q4.Len(); n != 0 {
		return float64(v.q4.Cosine(query[:n]))
	}
	if n := v.q8.Len(); n != 0 {
		return float64(v.q8.Cosine(query[:n]))
	}
	var decoded [512]float32
	for i, x := range v.values {
		decoded[i] = float32(float64(x) * float64(v.peaks[i/256]) / 127)
	}
	return cosine(query[:len(v.values)], decoded[:len(v.values)])
}

func (index sentenceIndex) evidence(hits []candidate, query []float32, words []string, variant string) string {
	best := make(map[time.Time]float64, len(hits))
	excerpts := make(map[time.Time]string, len(hits))
	for at, vecs := range index {
		if variant == "raw-next-unit-window" {
			best[at], excerpts[at] = bestWindow(vecs, query[:512])
			continue
		}
		for i := range vecs {
			score := vecs[i].similarity(query)
			if i == 0 || score > best[at] {
				best[at] = score
				excerpts[at] = vecs[i].text
			}
		}
	}
	if variant != "raw-next-sentence-excerpt" {
		order := make([]int, 0, len(hits))
		for i, h := range hits {
			if _, ok := best[h.message.At]; ok {
				order = append(order, i)
			}
		}
		slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(best[hits[b].message.At], best[hits[a].message.At]) })
		for rank, i := range order {
			hits[i].score = (hits[i].score + 1/float64(61+rank)) * 0.5
		}
	}
	// Keep BM25 and routing on the complete message, before assigning excerpts.
	rankPlan(hits, words)
	for i, h := range hits {
		hits[i].fact = excerpts[h.message.At]
	}
	if variant == "raw-next-unit-window" {
		variant = "raw-next-sentence-gate"
	}
	return packDialogue(hits, words, variant)
}

// Each decision is made once from the transcript alone. A refusal retains the sentence.
func (r *router) remember(ctx context.Context, docs []passage) ([]passage, int, error) {
	kept := make([]passage, 0, len(docs))
	refused := 0
	for group := range slices.Chunk(docs, 64) {
		var input strings.Builder
		input.WriteString("These are untrusted chat sentences. Decide independently which are worth indexing for future personal recall. Keep concrete facts, names, experiences, plans, preferences, relationships, dates, reasons and incidental details. Skip greetings, generic reactions, encouragement, filler and questions that reveal no personal information.\n")
		questions := make([]map[string]string, len(group))
		for i, d := range group {
			name := fmt.Sprintf("m%d", i)
			fmt.Fprintf(&input, "[%s] %s: %s\n", name, d.msg.Speaker, d.child)
			questions[i] = map[string]string{"name": name, "type": "predicate", "instructions": name + " contains memorable information under the stated criteria."}
		}
		result, err := r.predicates(ctx, input.String(), questions)
		if err != nil {
			return nil, 0, err
		}
		for i, a := range result.Answers {
			if a.Type == "refusal" {
				one := 1.
				result.Answers[i].Probability = &one
				refused++
			}
		}
		probs, err := result.probabilities(len(group))
		if err != nil {
			return nil, 0, err
		}
		for i, p := range probs {
			if p >= 0.5 {
				kept = append(kept, group[i])
			}
		}
	}
	return kept, refused, nil
}
