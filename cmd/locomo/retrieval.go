package main

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

func nextTrial(variant string) bool { return strings.HasPrefix(variant, "raw-next-") }
func pooled(variant string) bool {
	return variant == "raw-next-pool" || variant == "raw-next-all" || variant == "raw-next-unit-late"
}

const structuredReader = `Write compact evidence entries before answering. Attribute facts to the person they describe, using the speaker and the date header as provenance. For relative dates record the resolved event date in the fact. Distinguish plans from completed events and prefer explicit corrections. Separate direct statements from plausible inferences. Check every requested item and deduplicate repeated reports. Never treat a question alone as proof. Use an empty evidence list if nothing supports the answer.
Return JSON only {"evidence":[{"speaker":"name","date":"YYYY-MM-DD","fact":"brief detail","kind":"stated or inferred"}],"answer":"concise but complete answer"}.
`

// A cosine score normalizes the weighted sum. Neighbor lookups use
// LoCoMo's within-session turn offsets, independent of search rank.
func poolRanks(h []candidate, vectors [][]float32, q []float32) {
	byTime := make(map[time.Time]int, len(h))
	for i, x := range h {
		byTime[x.message.At] = i
	}
	scores := make([]float64, len(h))
	order := make([]int, len(h))
	sum := make([]float32, len(q))
	for i, x := range h {
		order[i] = i
		for k, val := range vectors[i] {
			sum[k] = 2 * val
		}
		for _, delta := range []time.Duration{-1, 1} {
			if j, ok := byTime[x.message.At.Add(delta)]; ok {
				for k, val := range vectors[j] {
					sum[k] += val
				}
			}
		}
		scores[i] = cosine(q, sum)
	}
	slices.SortStableFunc(order, func(i, j int) int { return cmp.Compare(scores[j], scores[i]) })
	for rank, i := range order {
		h[i].score = (h[i].score + 1/float64(61+rank)) / 2
	}
}

// Find terms shared by strong results or rare in the rest of the history.
// A term must be able to reach at least one other turn.
func bridgeWords(hits []candidate, query []string) []string {
	df, seed := map[string]int{}, map[string]int{}
	for i, h := range hits {
		seen := map[string]bool{}
		for _, w := range terms(h.message.Text) {
			if len(w) < 4 || !contentWord(w) || slices.Contains(query, w) || seen[w] {
				continue
			}
			seen[w] = true
			df[w]++
			if i < 6 {
				seed[w]++
			}
		}
	}
	var words []string
	for w, n := range seed {
		if df[w] > n && df[w] <= max(3, len(hits)/20) {
			words = append(words, w)
		}
	}
	slices.SortFunc(words, func(a, b string) int {
		return cmp.Or(cmp.Compare(seed[b], seed[a]), cmp.Compare(df[a], df[b]), strings.Compare(a, b))
	})
	return words[:min(6, len(words))]
}

func expandKeywords(hits []candidate, query []string) {
	words := bridgeWords(hits, query)
	if len(words) == 0 {
		return
	}
	before := make([]float64, len(hits))
	for i, h := range hits {
		before[i] = h.score
	}
	addKeywords(hits, words)
	for i := range hits {
		hits[i].score = (hits[i].score + before[i]) / 2
	}
	slices.SortStableFunc(hits, func(a, b candidate) int { return cmp.Compare(b.score, a.score) })
}

// Allocate space by semantic support, query overlap and speaker. Keep a
// short excerpt for adjacent replies even when their own vector ranks low.
func adaptiveEvidence(hits []candidate, semantic map[time.Time]float64, query []string) string {
	seen := map[string]bool{}
	kept := hits[:0]
	for _, h := range hits {
		m := h.message
		strength := 61 * semantic[m.At]
		nearby := 61 * max(semantic[m.At.Add(-time.Nanosecond)], semantic[m.At.Add(time.Nanosecond)])
		overlap := false
		for _, w := range terms(m.Text) {
			if contentWord(w) && slices.Contains(query, w) && w != strings.ToLower(m.Speaker) {
				overlap = true
				break
			}
		}
		named := slices.Contains(query, strings.ToLower(m.Speaker))
		switch {
		case overlap && (strength >= .75 || named && strength >= .6):
			// Preserve strong lexical and semantic matches verbatim.
		case strength >= .7:
			m.Text = selectSentences(m.Text, query, true)
		case overlap || strength >= .3 || nearby >= .6:
			m.Text = extractSentence(m.Text, query)
		default:
			continue
		}
		key := m.At.Format(time.DateOnly) + "\n" + m.Speaker + "\n" + strings.ToLower(m.Text)
		if seen[key] {
			continue
		}
		seen[key] = true
		h.message, h.fact = m, m.Text
		kept = append(kept, h)
	}
	return packMessages(kept, false, 8192, false, false)
}
