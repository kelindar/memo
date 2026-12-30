package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

type augSession struct {
	ID                 string `json:"session_id"`
	Timestamp, Summary string
	Memories           []struct{ Content, Context string }
	date               string
}

func loadAugmented(s sample) ([]augSession, error) {
	data, err := os.ReadFile(".locomo/memori-aa-review.json")
	if err != nil {
		return nil, err
	}
	var file struct {
		Conversations []struct {
			ID       string `json:"conv_id"`
			Sessions []augSession
		}
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, err
	}
	for _, c := range file.Conversations {
		if c.ID != s.ID {
			continue
		}
		if len(c.Sessions) == 0 {
			return nil, fmt.Errorf("empty conversation %s", s.ID)
		}
		for i := range c.Sessions {
			a := &c.Sessions[i]
			var stamp string
			if json.Unmarshal(s.Conversation[a.ID+"_date_time"], &stamp) != nil || stamp != a.Timestamp || a.Summary == "" || len(a.Memories) == 0 {
				return nil, fmt.Errorf("invalid session %s/%s", s.ID, a.ID)
			}
			t, err := time.Parse("3:04 pm on 2 January, 2006", stamp)
			if err != nil {
				return nil, err
			}
			a.date = "[" + t.Format(time.DateOnly) + "]"
		}
		return c.Sessions, nil
	}
	return nil, fmt.Errorf("missing conversation %s", s.ID)
}

// Prioritize dates contributing the most retained lines. Only add complete summaries.
func addSummaries(text string, sessions []augSession) string {
	counts := map[string]int{}
	date := ""
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "[") && len(line) >= 12 {
			date = line[:12]
			line = line[12:]
		}
		if strings.TrimSpace(line) != "" {
			counts[date]++
		}
	}
	order := slices.Clone(sessions)
	slices.SortStableFunc(order, func(a, b augSession) int { return cmp.Compare(counts[b.date], counts[a.date]) })
	for _, a := range order {
		line := a.date + " Summary: " + a.Summary + "\n"
		if counts[a.date] > 0 && len(text)+len(line) <= 8192 {
			text += line
		}
	}
	return text
}

func (r *router) factTrial(ctx context.Context, s sample, embed embedder, sessions []augSession, variant string, n, batch int) ([]verdict, error) {
	var docs []candidate
	var texts []string
	for _, a := range sessions {
		for _, m := range a.Memories {
			var d candidate
			d.message.Text = m.Content
			d.fact = m.Context
			d.episode = a.date
			docs = append(docs, d)
			texts = append(texts, m.Content+" "+m.Context)
		}
	}
	vectors, err := embed(ctx, texts)
	if err != nil {
		return nil, err
	}
	indices, tag := trialIndices(s, n, batch, trialBatches(variant))
	var trace []trialTrace
	var results []verdict
	for _, i := range indices {
		q := s.QA[i]
		v, err := embed.EmbedText(ctx, instruction+q.Question)
		if err != nil {
			return nil, err
		}
		// Keep the same top ten across all three reader variants.
		hits := slices.Clone(docs)
		rankKeywords(hits, terms(q.Question), 20, 1)
		order := make([]int, len(hits))
		scores := make([]float64, len(hits))
		for j := range hits {
			order[j] = j
			scores[j] = cosine(v[:512], vectors[j][:512])
		}
		slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(scores[b], scores[a]) })
		for rank, j := range order[:min(20, len(order))] {
			hits[j].score += 1 / float64(61+rank)
		}
		slices.SortStableFunc(hits, func(a, b candidate) int { return cmp.Compare(b.score, a.score) })
		evidence := ""
		for _, h := range hits[:min(10, len(hits))] {
			line := h.episode + " " + h.message.Text
			if variant != "memori-facts" {
				line += " (" + h.fact + ")"
			}
			if len(evidence)+len(line)+1 <= 8192 {
				evidence += line + "\n"
			}
		}
		if variant == "memori-full" {
			evidence = addSummaries(evidence, sessions)
		}
		out, err := r.generate(ctx, trialPrompt+evidence+"\nQuestion: "+q.Question)
		if err != nil {
			return nil, fmt.Errorf("%s/%d: %w", s.ID, i, err)
		}
		var answer struct{ Answer string }
		if json.Unmarshal([]byte(out), &answer) != nil || strings.TrimSpace(answer.Answer) == "" {
			return nil, fmt.Errorf("invalid answer %s/%d", s.ID, i)
		}
		correct, err := r.grade(ctx, q, []string{answer.Answer})
		if err != nil {
			return nil, err
		}
		results = append(results, verdict{s.ID, i, q.Category, correct})
		trace = append(trace, trialTrace{i, evidence, answer.Answer})
	}
	return saveTrial(s, variant, tag, trace, results)
}
