package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/kelindar/memo/cmd/locomo/internal/episodes"
)

type trial struct {
	questions            int
	control              []string
	compare              bool
	windows              bool
	rerank               bool
	packing              bool
	retries              int
	compose              bool
	outcomes             []outcome
	router               *router
	nano                 bool
	cache                map[string][]float32
	correct, alternative int
	count                int
}

const factualPrompt = `Write compact factual episodes for later recall. Use a short cue with the main names and topic. In each narrative use short clauses naming who did what, with whom, where and when. Preserve exact quantities, titles, relationships, reasons and list items. Distinguish plans from completed events and state what a correction replaced. Keep relative dates anchored to the speaker's message. Omit conversational filler and repeated reactions. Never add unsupported details.
`

func (t *trial) loadControl(s sample) error {
	if len(selection(s, max(10, t.questions))) < t.questions {
		return errors.New("too few distinct questions")
	}
	data, err := os.ReadFile(fmt.Sprintf(".locomo/qa/episodes-%s.answers", s.ID))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &t.control); err != nil {
		return err
	}
	if len(t.control) != len(s.QA) || slices.Contains(t.control, "") {
		return errors.New("incomplete Memo control answers")
	}
	return nil
}

// Stable within each conversation, independent of dataset order. Fill missing
// categories from the remaining questions and avoid repeated question text.
func selection(s sample, n int) []int {
	order := make([]int, len(s.QA))
	keys := make([][32]byte, len(order))
	for i, q := range s.QA {
		order[i] = i
		keys[i] = sha256.Sum256([]byte(s.ID + "\n" + q.Question))
	}
	slices.SortFunc(order, func(a, b int) int { return slices.Compare(keys[a][:], keys[b][:]) })
	quota := map[int]int{1: 2, 2: 2, 3: 1, 4: 3, 5: 2}
	seen := map[string]bool{}
	var selected, rest []int
	for _, i := range order {
		q := s.QA[i]
		if seen[q.Question] {
			continue
		}
		seen[q.Question] = true
		if quota[q.Category] > 0 {
			selected = append(selected, i)
			quota[q.Category]--
		} else {
			rest = append(rest, i)
		}
	}
	return append(selected, rest[:min(len(rest), n-len(selected))]...)
}

func (t *trial) score(ctx context.Context, s sample, b *episodes.Bank, dates map[string]string) error {
	n := max(10, t.questions)
	selected := selection(s, n)
	if len(selected) != n {
		return errors.New("need ten distinct questions")
	}
	// Read old full-run batches without ever requesting unselected questions.
	var offline router
	for _, queries := range queryBatches(s, dates) {
		queries = slices.DeleteFunc(queries, func(q string) bool { return t.cache[q] != nil })
		for batch := range slices.Chunk(queries, 32) {
			vectors, err := offline.batch(ctx, batch)
			if err != nil {
				continue
			}
			for i, v := range vectors {
				t.cache[batch[i]] = v
			}
		}
	}
	if t.compare || t.windows || t.rerank || t.packing {
		return t.compareRecall(ctx, s, b, dates, selected)
	}
	// Supply the same anonymous comparison answers as the full run, when available.
	var baselines [][]string
	for _, mode := range methods {
		if t.control != nil {
			break
		}
		if mode == "episodes" {
			continue
		}
		data, err := os.ReadFile(fmt.Sprintf(".locomo/qa/%s-%s.answers", mode, s.ID))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		var saved []string
		if err := json.Unmarshal(data, &saved); err != nil {
			return err
		}
		if len(saved) != len(s.QA) {
			return errors.New("baseline length mismatch")
		}
		baselines = append(baselines, saved)
	}
	for _, i := range selected {
		q := s.QA[i]
		results := b.Recall(ctx, instruction+q.Question)
		if t.compose {
			results = compose(results, q.Question)
		}
		text, err := pack(results, dates)
		if err != nil {
			return err
		}
		prompt := readPrompt(text, q.Question)
		a, err := t.router.read(ctx, model, prompt)
		if err != nil {
			return err
		}
		candidates := []string{a}
		if t.control != nil {
			candidates = []string{t.control[i], a}
		}
		if t.nano {
			alt, err := t.router.read(ctx, nano, prompt)
			if err != nil {
				return err
			}
			candidates = append(candidates, alt)
		}
		for _, saved := range baselines {
			candidates = append(candidates, saved[i])
		}
		scores, err := t.router.grade(ctx, q, candidates)
		if err != nil {
			return err
		}
		if t.control != nil {
			t.outcomes = append(t.outcomes, outcome{s.ID, i, q.Category, scores})
			continue
		}
		t.count++
		if scores[0] {
			t.correct++
		}
		if t.nano && scores[1] {
			t.alternative++
		}
	}
	return nil
}

func reportTrials(trials []trial) error {
	if trials[0].packing {
		return reportComparison(trials, []string{"control", "dates", "chronological", "both"}, ".locomo/packing.json")
	}
	if trials[0].rerank {
		return reportComparison(trials, []string{"vector", "reranked"}, ".locomo/rerank.json")
	}
	if trials[0].windows {
		var retries int
		for _, t := range trials {
			retries += t.retries
		}
		fmt.Printf("Adaptive retries=%d\n", retries)
		return reportComparison(trials, []string{"4 KiB", "8 KiB", "16 KiB", "adaptive"}, ".locomo/windows.json")
	}
	if trials[0].compose {
		return reportComparison(trials, []string{"control", "composed"}, ".locomo/compose.json")
	}
	if trials[0].control != nil {
		return reportComparison(trials, []string{"control", "factual"}, ".locomo/facts.json")
	}
	if trials[0].compare {
		return reportComparison(trials, variants, ".locomo/comparison.json")
	}
	var total, correct, other int
	for _, t := range trials {
		total += t.count
		correct += t.correct
		other += t.alternative
	}
	if total != 100 {
		return errors.New("incomplete 100-question benchmark")
	}
	fmt.Printf("LoCoMo Memo accuracy (%s): %d/%d\n", model, correct, total)
	if trials[0].nano {
		fmt.Printf("LoCoMo Memo accuracy (%s): %d/%d\n", nano, other, total)
	}
	return nil
}
