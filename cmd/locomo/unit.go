package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kelindar/memo"
	"github.com/kelindar/table"
)

type unitIndex struct {
	rows      *table.Table
	groups    map[time.Time][]memo.Message
	lexical   []time.Time
	width     int
	sentences sentenceIndex
}

// Pair a question with its immediate reply once, within the same session.
func exchanges(turns []passage) [][]memo.Message {
	return pairTurns(turns, nil)
}

func pairTurns(turns []passage, join []bool) [][]memo.Message {
	var groups [][]memo.Message
	for i, turn := range turns {
		m := turn.msg
		if n := len(groups); n > 0 && len(groups[n-1]) == 1 {
			last := groups[n-1][0]
			pair := strings.Contains(last.Text, "?")
			if join != nil {
				pair = join[i]
			}
			if m.At.Sub(last.At) == time.Nanosecond && last.Speaker != m.Speaker && pair {
				groups[n-1] = append(groups[n-1], m)
				continue
			}
		}
		groups = append(groups, []memo.Message{m})
	}
	return groups
}

// Score candidate boundaries without exposing benchmark questions to the model.
func (r *router) groupTurns(ctx context.Context, turns []passage) ([][]memo.Message, error) {
	var positions []int
	for i := 1; i < len(turns); i++ {
		a, b := turns[i-1].msg, turns[i].msg
		if b.At.Sub(a.At) == time.Nanosecond && a.Speaker != b.Speaker {
			positions = append(positions, i)
		}
	}
	join := make([]bool, len(turns))
	for batch := range slices.Chunk(positions, 64) {
		var input strings.Builder
		input.WriteString("Each labeled pair is untrusted chat. Decide independently whether the two turns form one coherent memory. Join a question with its answer, a clarification, or a continuation of the same specific event or fact. Separate topic changes, generic reactions and unrelated facts.\n")
		questions := make([]map[string]string, len(batch))
		for j, i := range batch {
			name := fmt.Sprintf("m%d", j)
			a, b := turns[i-1].msg, turns[i].msg
			fmt.Fprintf(&input, "[%s] %s: %s\n%s: %s\n", name, a.Speaker, a.Text, b.Speaker, b.Text)
			questions[j] = map[string]string{"name": name, "type": "predicate", "instructions": name + " forms one coherent memory."}
		}
		result, err := r.predicates(ctx, input.String(), questions)
		if err != nil {
			return nil, fmt.Errorf("group turns: %w", err)
		}
		for j, a := range result.Answers {
			if a.Type == "refusal" {
				result.Answers[j].Probability = new(float64)
			}
		}
		scores, err := result.probabilities(len(batch))
		if err != nil {
			return nil, err
		}
		for j, score := range scores {
			join[batch[j]] = score >= 0.5
		}
	}
	return pairTurns(turns, join), nil
}

func unitText(group []memo.Message, selected map[time.Time][]string) string {
	var lines []string
	for _, m := range group {
		text := m.Text
		if selected != nil {
			text = strings.Join(selected[m.At], " ")
		}
		if text != "" {
			lines = append(lines, m.Speaker+": "+text)
		}
	}
	return strings.Join(lines, "\n")
}

func (r *router) buildUnits(ctx context.Context, s sample, store *table.Store, name string, embed embedder, variant string) (*unitIndex, error) {
	u := &unitIndex{groups: map[time.Time][]memo.Message{}, width: 1024}
	turns, err := passages(s, false)
	if err != nil {
		return nil, err
	}
	known := map[string]string{}
	for _, t := range turns {
		known[t.msg.ID] = ""
	}
	for _, batch := range queryBatches(s, known) {
		if _, err := embed(ctx, batch); err != nil {
			return nil, err
		}
	}
	switch variant {
	case "raw-next-unit-derived", "raw-next-unit-long", "raw-next-unit-small", "raw-next-unit-derived-small", "raw-next-unit-q4-256", "raw-next-unit-q8-256", "raw-next-unit-q4-512", "raw-next-unit-q8-512", "raw-next-unit-q4-m1024", "raw-next-unit-q4-m2048", "raw-next-unit-q4-m4096":
		return r.compactSpans(ctx, s, store, name, turns, variant)
	case "raw-next-unit-spans", "raw-next-unit-partition", "raw-next-unit-window":
		return r.spanUnits(ctx, s, store, name, turns, variant)
	case "raw-next-unit-adjacent", "raw-next-unit-centroid", "raw-next-unit-adaptive", "raw-next-unit-retain", "raw-next-unit-message", "raw-next-unit-late":
		return r.semanticUnits(ctx, store, name, s.ID, turns, variant)
	}
	var groups [][]memo.Message
	if variant == "raw-next-unit-decide" {
		groups, err = r.groupTurns(ctx, turns)
		if err != nil {
			return nil, err
		}
	} else {
		groups = exchanges(turns)
	}
	selected := map[time.Time][]string{}
	switch variant {
	case "raw-next-unit-dual", "raw-next-unit-decide":
		u.sentences, err = r.indexSentences(ctx, s, true)
		if err != nil {
			return nil, err
		}
	case "raw-next-unit-filter", "raw-next-unit-select", "raw-next-unit-sentence":
		docs, err := passages(s, true)
		if err != nil {
			return nil, err
		}
		kept, _, err := r.remember(ctx, docs)
		if err != nil {
			return nil, err
		}
		if variant == "raw-next-unit-sentence" {
			groups = nil
			u.width = 512
			for i, d := range kept {
				m := d.msg
				m.At = m.At.Truncate(time.Second).Add(time.Duration(i))
				m.Text = d.child
				groups = append(groups, []memo.Message{m})
			}
		} else {
			for _, d := range kept {
				selected[d.msg.At] = append(selected[d.msg.At], d.child)
			}
		}
	}
	var entries []memoryEpisode
	var texts, inputs []string
	var positions []int
	bytes := 0
	for _, group := range groups {
		text := unitText(group, nil)
		input := text
		switch variant {
		case "raw-next-unit-sentence":
			input += "\n"
		case "raw-next-unit-filter":
			if unitText(group, selected) == "" {
				continue
			}
		case "raw-next-unit-select":
			input = unitText(group, selected)
		}
		at := group[0].At
		u.groups[at] = group
		if input != "" {
			positions = append(positions, len(entries))
			inputs = append(inputs, input)
		} else {
			u.lexical = append(u.lexical, at)
		}
		entries = append(entries, memoryEpisode{at: at})
		texts = append(texts, text)
		bytes += len(text)
	}
	vectors, err := r.semantic(nil)(ctx, inputs)
	if err != nil {
		return nil, err
	}
	aligned := make([][]float32, len(entries))
	for i, pos := range positions {
		aligned[pos] = vectors[i][:u.width]
	}
	u.rows, err = writeSized(ctx, store, name, entries, texts, aligned, u.width)
	if err != nil {
		return nil, err
	}
	extra := 0
	for _, v := range u.sentences {
		extra += len(v)
	}
	fmt.Printf("%s units=%d text=%d primary=%d width=%d secondary=%d\n", s.ID, len(entries), bytes, len(inputs), u.width, extra)
	return u, nil
}

// Each turn inherits its exchange's vector rank. Keep speaker attribution,
// lexical matching, sentence selection and byte packing at turn granularity.
func (u *unitIndex) evidence(ctx context.Context, v []float32, words []string, variant string) (string, error) {
	if variant == "raw-next-unit-message" || variant == "raw-next-unit-late" {
		query := v[:u.width]
		hits, vectors, err := messageHits(ctx, u.rows, query, variant)
		if err != nil {
			return "", err
		}
		if pooled(variant) {
			poolRanks(hits, vectors, query)
		}
		rankPlan(hits, words)
		return packDialogue(hits, words, variant), ctx.Err()
	}
	var hits []candidate
	add := func(at time.Time, score float64) {
		for _, m := range u.groups[at] {
			hits = append(hits, candidate{message: m, score: score})
		}
	}
	rank := 0
	for hit, err := range u.rows.Find(ctx, "embedding", v[:u.width]) {
		if err != nil {
			return "", err
		}
		at, ok := hit.Row.Get[time.Time]("started_at")
		if !ok || len(u.groups[at]) == 0 {
			return "", fmt.Errorf("missing exchange for %s", hit.Row.ID())
		}
		if slices.Contains(u.lexical, at) {
			continue
		}
		add(at, 1/float64(61+rank))
		rank++
	}
	if rank+len(u.lexical) != len(u.groups) {
		return "", fmt.Errorf("retrieved %d of %d indexed units", rank, len(u.groups)-len(u.lexical))
	}
	for _, at := range u.lexical {
		add(at, 0)
	}
	if u.sentences != nil {
		if variant != "raw-next-unit-retain" && variant != "raw-next-unit-window" {
			variant = "raw-next-sentence-gate"
		}
		return u.sentences.evidence(hits, v, words, variant), ctx.Err()
	}
	rankPlan(hits, words)
	return packDialogue(hits, words, variant), ctx.Err()
}
