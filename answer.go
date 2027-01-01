package memo

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/kelindar/memo/internal/reader"
)

// Answer uses up to maxBytes of evidence. Zero defaults to 8 KiB.
func (b *Bank) Answer(ctx context.Context, question string, maxBytes int) (string, error) {
	return b.AnswerAt(ctx, question, time.Time{}, maxBytes)
}

// AnswerAt uses the local calendar date at the supplied location. A zero
// date omits the reference. Only one generation sees the evidence. An
// optional question classification and a draft check may add two calls.
func (b *Bank) AnswerAt(ctx context.Context, question string, at time.Time, maxBytes int) (string, error) {
	if b.cfg.Generator == nil {
		return "", errors.New("memo: Answer requires a generator")
	}
	if maxBytes < 0 {
		return "", errors.New("memo: negative context limit")
	}
	if maxBytes == 0 {
		maxBytes = 8192
	}
	r, err := b.Prepare(ctx, question, maxBytes, nil)
	if err != nil {
		return "", err
	}
	q := reader.Input{Question: question, Evidence: reader.Evidence(r)}
	if !at.IsZero() {
		q.Date = at.Format(time.DateOnly)
	}
	answer, _, err := q.Answer(ctx, func(ctx context.Context, prompt string, target any) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		raw, err := b.cfg.Generator.GenerateText(ctx, prompt)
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
