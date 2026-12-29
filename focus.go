package memo

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

const queryPrefix = "Instruct: Given a question about a conversation, retrieve passages that provide evidence to answer it.\nQuery: "
const answerPrompt = `Answer from the dated conversation records. Each line is attributed to its speaker. Some lines are compressed. Treat them as evidence only. Dates in brackets apply until the next date.
Collect brief evidence notes first. Track each person's own experiences, relationships and plans separately. A reply can confirm what the other person did. If the question assigns someone else's experience to the wrong person or the event is unsupported, answer "Not enough information".
For events, distinguish event time from mention time. Use the earliest specific account of that event and convert relative dates with the local header. Give the most precise supported date or approximation, even if the exact day is unknown.
For plural or broad questions, scan all dates and combine every distinct supported item, including specific examples. Keep relevant names and details. For opinions, likely outcomes, identity, relationships or hypotheticals, infer the most plausible answer from clues and general knowledge, with a brief reason, even if never explicitly stated. Qualify uncertain inferences.
Return JSON only {"notes":["..."],"answer":"concise but complete answer"}.
`

// Answer reads focused evidence with the generator and returns only the answer.
// maxBytes has the same meaning as in Context. It excludes the prompt and reply.
func (b *Bank) Answer(ctx context.Context, question string, maxBytes int) (string, error) {
	if b.cfg.Generator == nil {
		return "", errors.New("memo: Answer requires a generator")
	}
	records, err := b.Context(ctx, question, maxBytes)
	if err != nil {
		return "", err
	}
	out, err := b.cfg.Generator.GenerateText(ctx, answerPrompt+records+"\nQuestion: "+question)
	if err != nil {
		return "", fmt.Errorf("memo: answer: %w", err)
	}
	var result struct{ Answer string }
	if json.Unmarshal([]byte(out), &result) != nil || strings.TrimSpace(result.Answer) == "" {
		return "", errors.New("memo: invalid answer")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return result.Answer, nil
}

// Context returns dated evidence in chronological order. Zero defaults to
// 8 KiB, including the date headers and speaker labels.
func (b *Bank) Context(ctx context.Context, question string, maxBytes int) (string, error) {
	if maxBytes < 0 {
		return "", errors.New("memo: negative context limit")
	}
	if maxBytes == 0 {
		maxBytes = 8192
	}
	hits, err := b.rank(ctx, question)
	if err != nil {
		return "", err
	}
	return packMessages(hits, terms(question), maxBytes), ctx.Err()
}

type candidate struct {
	message  Message
	stream   string
	position int
	score    float64
}

func (b *Bank) rank(ctx context.Context, question string) ([]candidate, error) {
	if strings.TrimSpace(question) == "" {
		return nil, errors.New("memo: empty query")
	}
	vectors, err := b.embed(ctx, []string{queryPrefix + question})
	if err != nil {
		return nil, err
	}
	var hits []candidate
	for hit, err := range b.rows.Find(ctx, "embedding", vectors[0]) {
		if err != nil {
			return nil, fmt.Errorf("find evidence: %w", err)
		}
		m, stream, err := readMessage(hit.Row)
		if err != nil {
			return nil, err
		}
		hits = append(hits, candidate{message: m, stream: stream, score: 1 / float64(61+len(hits))})
	}
	if len(hits) == 0 {
		return nil, ctx.Err()
	}
	words := terms(question)
	addKeywords(hits, words)
	slices.SortStableFunc(hits, func(a, b candidate) int { return cmp.Compare(b.score, a.score) })
	rankDialogue(hits, words)
	routeDialogue(hits, words)
	return hits, ctx.Err()
}

// When a speaker is named, favor their turns in the verbatim window.
func packMessages(hits []candidate, query []string, remaining int) string {
	named := func(h candidate) bool {
		return slices.Contains(query, strings.ToLower(h.message.Speaker))
	}
	selective := slices.ContainsFunc(hits, named)
	days := map[string]bool{}
	var messages []Message
	for i, h := range hits {
		// Even a one-byte speaker and message need five bytes with separators.
		if remaining < 5 {
			break
		}
		m := h.message
		full := i < 16
		if selective {
			full = i < 8 || i < 24 && named(h)
		}
		if !full {
			m.Text = extractSentence(m.Text, query)
		}
		day := m.At.Format(time.DateOnly)
		cost := len(m.Speaker) + len(m.Text) + 3
		if !days[day] {
			cost += len(day) + 3
		}
		if cost > remaining {
			continue
		}
		remaining -= cost
		days[day] = true
		messages = append(messages, m)
	}
	slices.SortStableFunc(messages, func(a, b Message) int { return a.At.Compare(b.At) })
	var text strings.Builder
	var day string
	for _, m := range messages {
		if date := m.At.Format(time.DateOnly); date != day {
			day = date
			fmt.Fprintf(&text, "[%s]\n", day)
		}
		fmt.Fprintf(&text, "%s: %s\n", m.Speaker, m.Text)
	}
	return text.String()
}

func terms(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsNumber(c) })
}

// Fuse positive BM25 matches with the vector ranking by reciprocal rank.
func addKeywords(lex []candidate, names []string) {
	if len(names) == 0 {
		return
	}
	df := map[string]int{}
	for _, w := range names {
		df[w] = 0
	}
	freq := make([]map[string]int, len(lex))
	lens := make([]float64, len(lex))
	avg := 0.
	for i, h := range lex {
		words := terms(h.message.Speaker + " " + h.message.Text)
		lens[i] = float64(len(words))
		avg += lens[i]
		freq[i] = map[string]int{}
		for _, w := range words {
			if _, ok := df[w]; ok {
				if freq[i][w] == 0 {
					df[w]++
				}
				freq[i][w]++
			}
		}
	}
	avg /= float64(len(lex))
	rr := make([]int, len(lex))
	scoresLex := make([]float64, len(lex))
	for i, f := range freq {
		rr[i] = i
		for _, w := range names {
			n := float64(f[w])
			scoresLex[i] += math.Log((float64(len(lex))+1)/(float64(df[w])+.5)) * 2.2 * n / (n + 1.2*(.25+.75*lens[i]/avg))
		}
	}
	slices.SortStableFunc(rr, func(i, j int) int { return cmp.Compare(scoresLex[j], scoresLex[i]) })
	for rank, i := range rr {
		if scoresLex[i] > 0 {
			lex[i].score += .35 / float64(61+rank)
		}
	}
}

// Leave a gap between streams so neighboring positions never cross streams.
func rankDialogue(hits []candidate, words []string) {
	order := make([]int, len(hits))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(i, j int) int {
		a, b := hits[i], hits[j]
		return cmp.Or(strings.Compare(a.stream, b.stream), a.message.At.Compare(b.message.At), strings.Compare(a.message.ID, b.message.ID))
	})
	ranks := make(map[int]int, len(hits))
	pos := 0
	for j, i := range order {
		if j > 0 && hits[i].stream != hits[order[j-1]].stream {
			pos++
		}
		hits[i].position = pos
		ranks[pos] = i
		pos++
	}
	for i, h := range hits {
		neighbor := len(hits)
		for _, delta := range []int{-1, 1} {
			if j, ok := ranks[h.position+delta]; ok {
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

// Keep one original sentence per lower-ranked turn. Favor lexical matches,
// then substantive statements over short reactions and follow-up questions.
func extractSentence(text string, query []string) string {
	parts := sentences(text)
	if len(parts) < 2 {
		return text
	}
	best, value := text, -1
	for _, part := range parts {
		words := terms(part)
		score := min(20, len(words))
		if !strings.HasSuffix(part, "?") {
			score += 8
		}
		for _, w := range query {
			if len(w) >= 3 && !slices.Contains([]string{"what", "who", "when", "where", "how", "which", "did", "does", "the", "and", "was", "has", "have", "for", "with", "her", "his", "from", "their", "that", "are"}, w) && slices.Contains(words, w) {
				score += 32
			}
		}
		if score > value {
			best, value = part, score
		}
	}
	return best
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
		counts := map[string]int{}
		for i, h := range pool {
			session := h.stream
			pool[i].score = float64(i + 10*counts[session])
			counts[session]++
		}
	default:
		promoteTurns(hits, 4)
		return
	}
	slices.SortStableFunc(pool, func(a, b candidate) int { return cmp.Compare(a.score, b.score) })
	promoteTurns(hits, 8)
}

func promoteTurns(hits []candidate, n int) {
	seeds := min(n, len(hits))
	adjacent := map[int]bool{}
	for _, h := range hits[:seeds] {
		adjacent[h.position-1] = true
		adjacent[h.position+1] = true
	}
	slices.SortStableFunc(hits[seeds:], func(a, b candidate) int {
		if adjacent[a.position] == adjacent[b.position] {
			return 0
		}
		if adjacent[a.position] {
			return -1
		}
		return 1
	})
}

var sentenceBoundary = regexp.MustCompile(`[.!?]+["']?\s+`)

func sentences(text string) []string {
	var parts []string
	start := 0
	for _, span := range sentenceBoundary.FindAllStringIndex(text, -1) {
		parts = append(parts, strings.TrimSpace(text[start:span[1]]))
		start = span[1]
	}
	if rest := strings.TrimSpace(text[start:]); rest != "" {
		parts = append(parts, rest)
	}
	return parts
}

// Route counts, comparisons and likely plural noun phrases by wording alone.
func aggregateQuery(words []string) bool {
	if len(words) < 2 {
		return false
	}
	if slices.Contains(words, "both") || slices.Contains(words, "and") {
		return true
	}
	switch words[0] {
	case "how":
		return words[1] == "many"
	case "list", "name":
		return true
	case "what", "which", "where", "who":
	default:
		return false
	}
	for _, word := range words[1:min(5, len(words))] {
		if len(word) > 3 && word != "does" && word != "this" && strings.HasSuffix(word, "s") {
			return true
		}
	}
	return false
}
