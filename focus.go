package memo

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/kelindar/memo/internal/segment"
)

const queryPrefix = "Instruct: Given a question about a conversation, retrieve passages that provide evidence to answer it.\nQuery: "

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
	message    Message
	stream     string
	position   int
	score      float64
	chunkScore float64
	uniqueTerm bool
	lo, hi     int
}

func (b *Bank) rank(ctx context.Context, question string) ([]candidate, error) {
	query, err := b.query(ctx, question)
	if err != nil {
		return nil, err
	}
	return b.rankVector(ctx, question, query)
}

func (b *Bank) query(ctx context.Context, question string) ([]float32, error) {
	if strings.TrimSpace(question) == "" {
		return nil, errors.New("memo: empty query")
	}
	vectors, err := b.embed(ctx, []string{queryPrefix + question})
	if err != nil {
		return nil, err
	}
	return vectors[0][:min(messageDims, b.cfg.Dims)], nil
}

func (b *Bank) rankVector(ctx context.Context, question string, query []float32) ([]candidate, error) {
	var hits []candidate
	for hit, err := range b.rows.Find(ctx, "embedding", query) {
		if err != nil {
			return nil, fmt.Errorf("find evidence: %w", err)
		}
		m, stream, err := readMessage(hit.Row)
		if err != nil {
			return nil, err
		}
		data, _ := hit.Row.Get[[]byte]("chunks")
		score, lo, hi, err := bestChunk(data, query)
		if err != nil {
			return nil, fmt.Errorf("read chunks for %q: %w", m.ID, err)
		}
		hits = append(hits, candidate{message: m, stream: stream, score: 1 / float64(61+len(hits)), chunkScore: score, lo: lo, hi: hi})
	}
	if len(hits) == 0 {
		return nil, ctx.Err()
	}
	order := make([]int, len(hits))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(hits[b].chunkScore, hits[a].chunkScore) })
	for rank, i := range order {
		hits[i].score = (hits[i].score + 1/float64(61+rank)) * .5
	}
	words := terms(question)
	addKeywords(hits, words)
	slices.SortStableFunc(hits, func(a, b candidate) int { return cmp.Compare(b.score, a.score) })
	rankDialogue(hits, words)
	return hits, ctx.Err()
}

// When a speaker is named, favor their turns in the verbatim window.
func packMessages(hits []candidate, query []string, remaining int) string {
	return renderMessages(selectMessages(hits, query, remaining))
}

func selectMessages(hits []candidate, query []string, remaining int) []Message {
	return selectMeasured(hits, query, remaining, nil)
}

func selectMeasured(hits []candidate, query []string, remaining int, count func(string) int) []Message {
	named := func(h candidate) bool {
		return slices.Contains(query, strings.ToLower(h.message.Speaker))
	}
	selective := slices.ContainsFunc(hits, named)
	// Reserve room for other turns when a lower-ranked message exceeds
	// an equal share of the original budget across the first 16 hits.
	share := remaining / 16
	days := map[string]bool{}
	var messages []Message
	for i, h := range hits {
		// Even a one-byte speaker and message need five bytes with separators.
		if remaining <= 0 || count == nil && remaining < 5 {
			break
		}
		m := h.message
		full := i < 16
		if selective {
			full = i < 8 || i < 24 && named(h)
		}
		size := len(m.Text)
		if count != nil && full && i >= 3 {
			size = count(m.Text)
		}
		if !full || i >= 3 && size > share {
			m.Text = h.excerpt()
		}
		day := m.At.Format(time.DateOnly)
		cost := len(m.Speaker) + len(m.Text) + 3
		if count != nil {
			cost = count(m.Speaker + ": " + m.Text + "\n")
			if !days[day] {
				cost += count("[" + day + "]\n")
			}
		} else if !days[day] {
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
	return messages
}

func renderMessages(messages []Message) string {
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
			if n > 0 && df[w] == 1 {
				lex[i].uniqueTerm = true
			}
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
	dialogue := false
	for j, i := range order {
		if j > 0 {
			prev := hits[order[j-1]]
			if hits[i].stream != prev.stream {
				pos++
			} else if hits[i].message.Speaker != prev.message.Speaker {
				dialogue = true
			}
		}
		hits[i].position = pos
		ranks[pos] = i
		pos++
	}
	// Keep positions for rendering, but adjacent passages alone do not imply a reply.
	if !dialogue {
		return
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
	routeDialogue(hits, words)
}

func routeDialogue(hits []candidate, words []string) {
	if len(words) == 0 {
		return
	}
	people := map[string]bool{}
	for _, h := range hits {
		if slices.Contains(words, strings.ToLower(h.message.Speaker)) {
			people[h.message.Speaker] = true
		}
	}
	if len(people) < 2 {
		promoteTurns(hits, 4)
		return
	}

	// Interleave speakers without changing the order within each speaker.
	pool := hits[:min(len(hits), 120)]
	counts := map[string]int{}
	for i, h := range pool {
		speaker := h.message.Speaker
		pool[i].score = float64(counts[speaker])
		counts[speaker]++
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

func sentences(text string) []string { return segment.Sentences(text) }
