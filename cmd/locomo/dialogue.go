package main

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/kelindar/memo"
)

// Apply the rank weighting from the offline evidence audit. The timestamp
// offset within each LoCoMo session is the turn number in nanoseconds.
func rankDialogue(hits []candidate, words []string) {
	ranks := make(map[time.Time]int, len(hits))
	for i, h := range hits {
		ranks[h.message.At] = i
	}
	for i, h := range hits {
		neighbor := len(hits)
		for _, delta := range []time.Duration{-1, 1} {
			if j, ok := ranks[h.message.At.Add(delta)]; ok {
				neighbor = min(neighbor, j)
			}
		}
		cost := math.Pow(float64(i+30), .75) * math.Pow(float64(neighbor+30), .25)
		if slices.Contains(words, strings.ToLower(h.message.Speaker)) {
			cost *= .5
		}
		hits[i].score = cost
	}
	slices.SortStableFunc(hits, func(a, b candidate) int { return cmp.Compare(a.score, b.score) })
}

// Include one preceding turn when embedding, never in the stored message.
func contextInputs(messages []memo.Message, texts []string) []string {
	out := slices.Clone(texts)
	for i := 1; i < len(out); i++ {
		if messages[i].At.Sub(messages[i-1].At) == time.Nanosecond {
			out[i] = texts[i-1] + "\n" + texts[i]
		}
	}
	return out
}

// Keep one original sentence per lower-ranked turn. Favor lexical matches,
// then substantive statements over short reactions and follow-up questions.
func extractSentence(text string, query []string) string {
	return selectSentences(text, query, false)
}

func selectSentences(text string, query []string, expand bool) string {
	parts := sentences(text)
	if len(parts) < 2 {
		return text
	}
	best := bestSentence(parts, query)
	if !expand {
		return parts[best]
	}
	return expandSentence(parts, query, best)
}

func bestSentence(parts, query []string) int {
	best, value := 0, -1
	for i, part := range parts {
		words := terms(part)
		score := min(20, len(words))
		if !strings.HasSuffix(part, "?") {
			score += 8
		}
		for _, w := range query {
			if contentWord(w) && slices.Contains(words, w) {
				score += 32
			}
		}
		if score > value {
			best, value = i, score
		}
	}
	return best
}

func sentenceWindow(text string, query []string) string {
	parts := sentences(text)
	if len(parts) < 3 {
		return text
	}
	best := bestSentence(parts, query)
	start := max(0, best-1)
	return strings.Join(parts[start:start+2], " ")
}

func expandSentence(parts, query []string, best int) string {
	// Add one more matching sentence, or a neighboring date or explanation.
	second, priority := -1, 0
	for i, part := range parts {
		if i == best {
			continue
		}
		score := 0
		for _, w := range terms(part) {
			if contentWord(w) && slices.Contains(query, w) {
				score += 2
			}
			if (i == best-1 || i == best+1) && (w[0] >= '0' && w[0] <= '9' || slices.Contains([]string{"because", "since", "after", "before", "last", "next", "yesterday", "tomorrow", "but", "instead"}, w)) {
				score++
			}
		}
		if score > priority {
			second, priority = i, score
		}
	}
	if second < 0 {
		return parts[best]
	}
	return parts[min(best, second)] + " " + parts[max(best, second)]
}

func contentWord(w string) bool {
	return len(w) >= 3 && !slices.Contains([]string{"what", "who", "when", "where", "how", "which", "did", "does", "the", "and", "was", "has", "have", "for", "with", "her", "his", "from", "their", "that", "are"}, w)
}

func routeDialogue(hits []candidate, words []string) {
	if len(words) == 0 {
		return
	}
	pool := hits[:min(len(hits), 120)]
	people := map[string]bool{}
	for _, h := range hits {
		if slices.Contains(words, strings.ToLower(h.message.Speaker)) {
			people[h.message.Speaker] = true
		}
	}
	temporal := words[0] == "when" || slices.Contains(words, "date") || slices.Contains(words, "year")
	switch {
	case temporal:
		for i, h := range pool {
			pool[i].score = float64(i + 30)
			for _, w := range terms(h.message.Text) {
				if slices.Contains([]string{"last", "next", "ago", "yesterday", "today", "tomorrow", "week", "month", "year", "since", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}, w) || w[0] >= '0' && w[0] <= '9' {
					pool[i].score *= .65
					break
				}
			}
		}
	case len(people) > 1:
		counts := map[string]int{}
		for i, h := range pool {
			speaker := h.message.Speaker
			pool[i].score = float64(counts[speaker])
			counts[speaker]++
		}
	case aggregateQuery(words):
		counts := map[int64]int{}
		for i, h := range pool {
			session := h.message.At.Unix()
			pool[i].score = float64(i + 10*counts[session])
			counts[session]++
		}
	default:
		promoteTurns(hits, 4)
		return
	}
	slices.SortStableFunc(pool, func(a, b candidate) int { return cmp.Compare(a.score, b.score) })
	promoteNeighbors(hits)
}

func packDialogue(hits []candidate, words []string, variant string) string {
	return packMessages(compressDialogue(hits, words, variant), false, 8192, false, false)
}

func compressDialogue(hits []candidate, words []string, variant string) []candidate {
	named := func(m memo.Message) bool { return slices.Contains(words, strings.ToLower(m.Speaker)) }
	selective := (nextTrial(variant) || variant == "raw-pack-selective" || variant == "raw-pack-duo" || variant == "raw-pack-all") && slices.ContainsFunc(hits, func(h candidate) bool { return named(h.message) })
	expand := variant == "raw-pack-sentences" || variant == "raw-pack-all"
	var pairs map[int]int
	if variant == "raw-pack-pairs" || variant == "raw-pack-all" {
		pairs = replyPairs(hits)
	}
	packed := hits[:0]
	for i, h := range hits {
		if j, ok := pairs[i]; ok {
			if j < i {
				continue
			}
			a, b := h.message, hits[j].message
			if b.At.Before(a.At) {
				a, b = b, a
			}
			// Adjacent same-session turns share one date header. Charge both lines together.
			a.Text += "\n" + b.Speaker + ": " + b.Text
			packed = append(packed, candidate{message: a, fact: a.Text})
			continue
		}
		full := i < 16
		if selective {
			full = i < 8 || i < 24 && named(h.message)
		}
		if !full && h.fact != "" && (variant == "raw-next-sentence-excerpt" || variant == "raw-next-sentence-both" || variant == "raw-next-sentence-gate") {
			h.message.Text = h.fact
		} else if !full && (variant == "raw-next-window" || variant == "raw-next-joint") {
			h.message.Text = sentenceWindow(h.message.Text, words)
		} else if !full {
			h.message.Text = selectSentences(h.message.Text, words, expand)
		}
		h.fact = h.message.Text
		packed = append(packed, h)
	}
	return packed
}

// Pair disjoint turns in relevance order. LoCoMo numbers turns within a
// session in nanoseconds, so a reply never crosses a session boundary.
func replyPairs(hits []candidate) map[int]int {
	byTime := make(map[time.Time]int, len(hits))
	for i, h := range hits {
		byTime[h.message.At] = i
	}
	pairs := map[int]int{}
	for i, h := range hits {
		if _, used := pairs[i]; used {
			continue
		}
		j, exists := byTime[h.message.At.Add(-time.Nanosecond)]
		if !exists {
			continue
		}
		if _, used := pairs[j]; used {
			continue
		}
		prev := hits[j].message
		if prev.Speaker == h.message.Speaker || !strings.Contains(prev.Text, "?") {
			continue
		}
		words := terms(h.message.Text)
		if len(words) > 12 && !slices.Contains([]string{"yes", "no", "yeah", "yep", "it", "they", "that", "this", "absolutely", "definitely"}, words[0]) {
			continue
		}
		pairs[i], pairs[j] = j, i
	}
	return pairs
}
