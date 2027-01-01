package memo

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
)

// Answer reads one evidence packet. Optional question classification and
// draft verification can add two generator calls without the packet.
func (b *Bank) Answer(ctx context.Context, question string, opts ...Option) (string, error) {
	if b.defaults.Generate == nil {
		return "", errors.New("memo: Answer requires a generator")
	}
	q, err := b.prepare(ctx, question, opts)
	if err != nil {
		return "", err
	}
	answer, _, err := q.Answer(ctx, func(ctx context.Context, prompt string, target any) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		raw, err := b.defaults.Generate(ctx, prompt)
		if err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(raw), target); err != nil {
			return err
		}
		return ctx.Err()
	})
	return answer, err
}

// Preserve three anchors and discount speakers whose turns exceed a fair share.
func balance(hits []candidate, limit int) []candidate {
	return balanceMeasured(hits, limit, func(s string) int { return len(s) })
}

func balanceMeasured(hits []candidate, limit int, count func(string) int) []candidate {
	type volume struct{ size, turns int }
	sizes := map[string]volume{}
	for _, h := range hits[:min(64, len(hits))] {
		v := sizes[h.message.Speaker]
		v.size += count(h.message.Text)
		v.turns++
		sizes[h.message.Speaker] = v
	}
	for i, h := range hits {
		v := sizes[h.message.Speaker]
		cost := i
		if i >= 3 && float64(v.size) > float64(limit/16)*float64(v.turns) {
			cost *= 5
		}
		hits[i].score = float64(cost)
	}
	return sortCosts(hits)
}

func sortCosts(hits []candidate) []candidate {
	slices.SortStableFunc(hits, func(a, b candidate) int { return cmp.Compare(a.score, b.score) })
	return hits
}
