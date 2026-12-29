package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/kelindar/memo"
	"github.com/kelindar/table"
)

// Route counts, comparisons and likely plural noun phrases by wording alone.
func aggregateQuery(words []string) bool {
	if len(words) < 2 {
		return false
	}
	if slices.Contains(words, "both") || slices.Contains(words, "and") {
		return true
	}
	if !collectionQuery(words) {
		return false
	}
	switch words[0] {
	case "how", "list", "name":
		return true
	}
	for _, word := range words[1:min(5, len(words))] {
		if len(word) > 3 && word != "does" && word != "this" && strings.HasSuffix(word, "s") {
			return true
		}
	}
	return false
}

const aggregateRule = `Before answering, build a compact evidence list. For each distinct answer item cite its supporting speaker line number (count speaker lines starting at 1, excluding date headers). For lists include every supported example, even if mentioned only once in passing. For counts merge retellings of the same event. For comparisons gather each subject separately. For temporal answers distinguish event dates from mention dates. Check the answer against the collected items and remove duplicates. Keep the evidence values short. Return JSON only {"evidence":[{"value":"short item","source":1}],"answer":"concise but complete answer"}.
`

// Diversify the verbatim window, preserving the remaining fact order.
func diversify(ctx context.Context, embed embedder, hits []candidate) error {
	pool := hits[:min(64, len(hits))]
	if len(pool) <= 16 {
		return nil
	}
	texts := make([]string, len(pool))
	for i, h := range pool {
		texts[i] = content([]memo.Message{h.message})
	}
	vectors, err := embed(ctx, texts)
	if err != nil {
		return err
	}
	chosen := make([]bool, len(pool))
	similarity := make([]float64, len(pool))
	counts := map[string]int{}
	order := make([]candidate, 0, len(pool))
	for range 16 {
		best, value := -1, -1.0
		for i, h := range pool {
			if chosen[i] {
				continue
			}
			score := h.score/pool[0].score - .3*similarity[i] - .15*float64(min(2, counts[h.episode]))
			if score > value {
				best, value = i, score
			}
		}
		chosen[best] = true
		order = append(order, pool[best])
		counts[pool[best].episode]++
		for i := range pool {
			if !chosen[i] {
				similarity[i] = max(similarity[i], cosine(vectors[i], vectors[best]))
			}
		}
	}
	for i, h := range pool {
		if !chosen[i] {
			order = append(order, h)
		}
	}
	copy(pool, order)
	return nil
}

const searchPrompt = "Based on the first matches, identify one missing link, overlooked example or alternative context needed to complete the answer. Search for complementary evidence in the same history. Use the person's name, relevant clues and different wording. Avoid repeating known items. If already complete or a simple question with a direct answer, return an empty query. Return only JSON {\"query\":\"one short retrieval question or empty string\"}.\n"

func (r *router) searchAgain(ctx context.Context, rows *table.Table, embed embedder, question string, hits []candidate) error {
	preview := packMessages(hits[:min(len(hits), 10)], false, 1400, false, false)
	out, err := r.generate(ctx, searchPrompt+preview+"Question: "+question)
	if err != nil {
		return err
	}
	var reply struct{ Query string }
	if err := json.Unmarshal([]byte(out), &reply); err != nil {
		return err
	}
	query := strings.TrimSpace(reply.Query)
	if query == "" || query == question {
		return nil
	}
	v, err := embed.EmbedText(ctx, instruction+query)
	if err != nil {
		return err
	}
	bonus := map[string]float64{}
	for hit, err := range rows.Find(ctx, "embedding", v) {
		if err != nil {
			return err
		}
		if !strings.HasPrefix(hit.Row.ID(), "m:") {
			continue
		}
		src, ok := hit.Row.Get[[]memo.Message]("sources")
		if !ok || len(src) != 1 {
			return fmt.Errorf("invalid source for %s", hit.Row.ID())
		}
		bonus[src[0].ID] = .55 / float64(61+len(bonus))
		if len(bonus) == 16 {
			break
		}
	}
	for i, h := range hits {
		hits[i].score += bonus[h.message.ID]
	}
	slices.SortStableFunc(hits, func(a, b candidate) int { return cmp.Compare(b.score, a.score) })
	return ctx.Err()
}

const atomPrompt = "Extract 2-3 independent facts per numbered message, each at most 12 words, with explicit names. Preserve incidental items, activities, places, dates and relationships. Keep each self-contained. Do not infer unsupported details or turn questions into claims. Omit messages with fewer than two facts. Return only JSON mapping message numbers to arrays of facts like {\"1\":[\"...\",\"...\"]}.\n"

func density(d trialDoc) int {
	text := d.sources[0].Text
	return len(strings.Fields(text)) + 4*(strings.Count(text, ",")+strings.Count(text, " and ")+len(sentences(text)))
}

// Bound extraction cost per history. Atom rows vote for the parent message only.
func (r *router) atomicDocs(ctx context.Context, docs []trialDoc) ([]trialDoc, error) {
	slices.SortStableFunc(docs, func(a, b trialDoc) int { return cmp.Compare(density(b), density(a)) })
	docs = docs[:min(32, len(docs))]
	var atoms []trialDoc
	for batch := range slices.Chunk(docs, 16) {
		var prompt strings.Builder
		prompt.WriteString(atomPrompt)
		for i, d := range batch {
			fmt.Fprintf(&prompt, "%d. %s", i+1, content(d.sources))
		}
		out, err := r.generate(ctx, prompt.String())
		if err != nil {
			return nil, err
		}
		var facts map[int][]string
		if err := json.Unmarshal([]byte(out), &facts); err != nil {
			return nil, err
		}
		for i, d := range batch {
			items := facts[i+1]
			if len(items) < 2 {
				continue
			}
			for j, item := range items[:min(3, len(items))] {
				if strings.TrimSpace(item) == "" {
					continue
				}
				atoms = append(atoms, trialDoc{fmt.Sprintf("atom:%s:%d", d.sources[0].ID, j), item, item, d.sources})
			}
		}
	}
	return atoms, nil
}
