package memo

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kelindar/memo/internal/reader"
)

// Answer reads and selectively reviews conversation evidence without a
// reference date. See AnswerAt for byte limits and provider calls.
func (b *Bank) Answer(ctx context.Context, question string, maxBytes int) (string, error) {
	return b.AnswerAt(ctx, question, time.Time{}, maxBytes)
}

// AnswerAt uses the calendar date at the supplied location for relative questions.
// A zero date omits the reference. Each reading gets at most maxBytes of evidence
// including any draft. Zero defaults to 8 KiB. Instructions and question are extra.
// With a reference date, Memo checks dated notes for updates and reconciles
// uncertain answers with the retry. Without one, it can expand the search.
// Up to four generator calls and two additional search embeddings may be used.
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
	query, err := b.query(ctx, question)
	if err != nil {
		return "", err
	}
	hits, err := b.rankVector(ctx, question, query)
	if err != nil {
		return "", err
	}
	suffix := "\nQuestion: " + question
	if !at.IsZero() {
		suffix = "\nQuestion from user on " + at.Format(time.DateOnly) + ": " + question
	}
	words := terms(question)
	first := packMessages(balance(slices.Clone(hits), maxBytes), words, maxBytes)
	draft, err := b.read(ctx, reader.Read+first+suffix)
	if err != nil {
		return "", err
	}
	// Answer-only generators predate structured abstention.
	if draft.Abstain == nil || len(hits) == 0 {
		return draft.Answer, nil
	}
	dated := !at.IsZero() && len(draft.Notes) > 0
	if *draft.Abstain {
		return b.retry(ctx, hits, question, suffix, draft, maxBytes, dated)
	}
	if dated {
		return b.reviewUpdate(ctx, draft, suffix, maxBytes)
	}
	extra, err := b.expand(ctx, question, query)
	if err != nil {
		return "", err
	}
	if len(extra) == 0 {
		return draft.Answer, nil
	}
	records := packMessages(balance(interleave([][]candidate{hits, extra[0], extra[1]}), maxBytes), words, maxBytes)
	if records == packMessages(hits, words, maxBytes) {
		return draft.Answer, nil
	}
	packet := reader.ReviewPacket(draft.Answer, records, maxBytes)
	if packet == "" {
		return draft.Answer, nil
	}
	reviewed, err := b.read(ctx, reader.Review+packet+suffix)
	return reviewed.Answer, err
}

// With an as-of date, check for a superseded fact instead of expanding the query.
func (b *Bank) reviewUpdate(ctx context.Context, draft reading, suffix string, limit int) (string, error) {
	if len(draft.raw) > limit {
		return draft.Answer, nil
	}
	var change struct{ Kind, Old, New, Correction string }
	if _, err := b.generate(ctx, reader.Update+draft.raw+suffix, &change); err != nil {
		return "", err
	}
	if change.Kind != "update" || change.Old == "" || change.New == "" || change.Old == change.New || strings.TrimSpace(change.Correction) == "" {
		return draft.Answer, nil
	}
	var notes []string
	if json.Unmarshal(draft.Notes, &notes) != nil {
		return draft.Answer, nil
	}
	quotes := func(value string) bool {
		return slices.ContainsFunc(notes, func(note string) bool { return strings.Contains(note, value) })
	}
	if !quotes(change.Old) || !quotes(change.New) {
		return draft.Answer, nil
	}
	return change.Correction, nil
}

func (b *Bank) retry(ctx context.Context, hits []candidate, question, suffix string, draft reading, maxBytes int, dated bool) (string, error) {
	words := terms(question)
	original := packMessages(hits, words, maxBytes)
	next, err := b.read(ctx, reader.Reason+original+suffix)
	if err != nil {
		return "", err
	}
	if next.Abstain != nil && *next.Abstain {
		next, err = b.read(ctx, reader.Nearby+packMessages(nearby(hits), words, maxBytes)+suffix)
		if err != nil {
			return "", err
		}
	}
	if speakerConflict(hits, words, next.Answer) {
		data, _ := json.Marshal(map[string]string{"question": question, "reply": next.Answer})
		if len(data) > maxBytes {
			return draft.Answer, nil
		}
		var check struct{ Matches *bool }
		if _, err := b.generate(ctx, reader.Scope+string(data), &check); err != nil {
			return "", err
		}
		if check.Matches == nil {
			return "", errors.New("memo: missing scope decision")
		}
		if !*check.Matches {
			return draft.Answer, nil
		}
		return next.Answer, nil
	}
	if !dated {
		return next.Answer, nil
	}
	second, _ := json.Marshal(next.Answer)
	packet := "First: " + draft.raw + "\nSecond: " + string(second)
	if len(packet) > maxBytes {
		return next.Answer, nil
	}
	var verdict struct{ Answer *string }
	if _, err := b.generate(ctx, reader.Confirm+packet+suffix, &verdict); err != nil {
		return "", err
	}
	if verdict.Answer == nil {
		return "", errors.New("memo: missing confirmation")
	}
	if strings.TrimSpace(*verdict.Answer) == "" {
		return next.Answer, nil
	}
	return *verdict.Answer, nil
}

// Check both complementary searches before scanning the table again.
func (b *Bank) expand(ctx context.Context, question string, query []float32) ([][]candidate, error) {
	var plan struct{ Queries []string }
	if _, err := b.generate(ctx, reader.Plan+question, &plan); err != nil {
		return nil, err
	}
	if plan.Queries == nil {
		return nil, errors.New("memo: missing search plan")
	}
	if len(plan.Queries) < 2 {
		return nil, nil
	}
	searches := plan.Queries[:2]
	if strings.TrimSpace(searches[0]) == "" || strings.TrimSpace(searches[1]) == "" {
		return nil, errors.New("memo: empty search")
	}
	vectors, err := b.embed(ctx, []string{queryPrefix + searches[0], queryPrefix + searches[1]})
	if err != nil {
		return nil, err
	}
	for _, v := range vectors {
		if cosine(query, v[:len(query)]) < 0.70 {
			return nil, nil
		}
	}
	lists := make([][]candidate, 0, 2)
	for i, q := range searches {
		extra, err := b.rankVector(ctx, q, vectors[i][:len(query)])
		if err != nil {
			return nil, err
		}
		lists = append(lists, extra)
	}
	return lists, nil
}

type reading struct {
	raw     string
	Notes   json.RawMessage
	Answer  string
	Abstain *bool
}

func (b *Bank) read(ctx context.Context, prompt string) (reading, error) {
	var out reading
	raw, err := b.generate(ctx, prompt, &out)
	if err != nil {
		return reading{}, err
	}
	if strings.TrimSpace(out.Answer) == "" {
		return reading{}, errors.New("memo: invalid answer")
	}
	out.raw = raw
	return out, nil
}

func (b *Bank) generate(ctx context.Context, prompt string, out any) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	raw, err := b.cfg.Generator.GenerateText(ctx, prompt)
	if err != nil {
		return "", fmt.Errorf("memo: answer: %w", err)
	}
	if err := json.Unmarshal([]byte(raw), out); err != nil {
		return "", fmt.Errorf("memo: decode response: %w", err)
	}
	return raw, ctx.Err()
}

func speakerConflict(hits []candidate, requested []string, answer string) bool {
	mentioned := terms(answer)
	var named, other bool
	for _, h := range hits {
		speaker := strings.ToLower(h.message.Speaker)
		if slices.Contains(requested, speaker) {
			named = true
		} else if slices.Contains(mentioned, speaker) {
			other = true
		}
		if named && other {
			return true
		}
	}
	return false
}

// Preserve three anchors and discount speakers whose turns exceed a fair share.
func balance(hits []candidate, limit int) []candidate {
	type volume struct{ bytes, turns int }
	sizes := map[string]volume{}
	for _, h := range hits[:min(64, len(hits))] {
		v := sizes[h.message.Speaker]
		v.bytes += len(h.message.Text)
		v.turns++
		sizes[h.message.Speaker] = v
	}
	for i, h := range hits {
		v := sizes[h.message.Speaker]
		cost := i
		if i >= 3 && float64(v.bytes) > float64(limit/16)*float64(v.turns) {
			cost *= 5
		}
		hits[i].score = float64(cost)
	}
	return sortCosts(hits)
}

// Promote close turns by the same speaker in the same stream.
func nearby(hits []candidate) []candidate {
	for i, h := range hits {
		cost := i
		if i >= 3 {
			cost += 10
			for _, seed := range hits[:3] {
				distance := max(h.position-seed.position, seed.position-h.position)
				if h.stream == seed.stream && h.message.Speaker == seed.message.Speaker && distance <= 6 {
					cost = min(cost, 3+distance)
				}
			}
		}
		hits[i].score = float64(cost)
	}
	return sortCosts(hits)
}

func sortCosts(hits []candidate) []candidate {
	slices.SortStableFunc(hits, func(a, b candidate) int { return cmp.Compare(a.score, b.score) })
	return hits
}

// Take three unseen original hits per hit from each complementary search.
func interleave(lists [][]candidate) []candidate {
	seen := make(map[string]bool)
	n := len(lists[0])
	merged := make([]candidate, 0, n)
	for len(lists[0]) > 0 && len(merged) < n {
		for i, list := range lists {
			count := 1
			if i == 0 {
				count = 3
			}
			for len(list) > 0 && count > 0 {
				h := list[0]
				list = list[1:]
				if !seen[h.message.ID] {
					seen[h.message.ID] = true
					merged = append(merged, h)
					count--
				}
			}
			lists[i] = list
		}
	}
	return merged
}
