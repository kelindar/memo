package memo

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Evidence packs mixed conversations and reference passages into limit units.
// count must return a nonnegative size and zero for "" (nil counts UTF-8 bytes).
// Conversation-only banks use Answer's first-pass packing and ignore rewrites.
// Optional rewrites search the same bank for additional reference passages.
// The counter and rewrites are used only during this call. No generator is used.
//
// A source is all messages by one speaker in the original search snapshot.
// Small sources may be included in full even if unrelated to the question.
// Completeness describes stored records only. Use one bank per access scope.
func (b *Bank) Evidence(ctx context.Context, question string, limit int, count func(string) int, rewrites ...string) (string, error) {
	if limit <= 0 {
		return "", errors.New("memo: evidence limit must be positive")
	}
	if !valid(question) {
		return "", errors.New("memo: empty query")
	}
	for _, q := range rewrites {
		if !valid(q) {
			return "", errors.New("memo: empty rewrite")
		}
	}
	hits, err := b.rank(ctx, question)
	if err != nil || len(hits) == 0 {
		return "", err
	}
	// Balance compares byte lengths. Use its default window for custom units.
	window := limit
	if count != nil {
		window = 8192
	}
	balance(hits, window)
	participants := dialogueSpeakers(hits)
	var packet string
	if slices.ContainsFunc(hits, func(h candidate) bool { return !participants[h.message.Speaker] }) {
		if count == nil {
			count = func(s string) int { return len(s) }
		}
		var extra [][]candidate
		for _, q := range rewrites {
			list, err := b.rank(ctx, q)
			if err != nil {
				return "", err
			}
			extra = append(extra, balance(list, window))
		}
		packet = evidence(hits, extra, participants, limit, count)
	} else {
		turns := selectMeasured(hits, terms(question), limit, count)
		packet = fitTurns("", turns, limit, count)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return packet, nil
}

// A speaker who participates in a conversation may also have solo streams.
func dialogueSpeakers(hits []candidate) map[string]bool {
	first := make(map[string]string)
	participants := make(map[string]bool)
	for _, h := range hits {
		s := h.message.Speaker
		if prev := first[h.stream]; prev == "" {
			first[h.stream] = s
		} else if prev != s {
			participants[prev], participants[s] = true, true
		}
	}
	return participants
}

func fitTurns(prefix string, turns []Message, limit int, count func(string) int) string {
	for {
		text := prefix + renderMessages(turns)
		if count == nil || count(text) <= limit || len(turns) == 0 {
			return text
		}
		turns = turns[:len(turns)-1]
	}
}

func evidence(hits []candidate, extra [][]candidate, participants map[string]bool, limit int, count func(string) int) string {
	// Find returns the entire vector ranking. Group before selecting any hits.
	sources := make(map[string][]Message)
	byID := make(map[string]*candidate, len(hits))
	positions := make(map[int]*candidate, len(hits))
	for i := range hits {
		h := &hits[i]
		m := h.message
		if participants[m.Speaker] {
			positions[h.position] = h
		} else {
			byID[m.ID] = h
		}
		sources[m.Speaker] = append(sources[m.Speaker], m)
	}
	prefix := completeSources(hits, sources, limit, count)

	// Bound packing work after completeness and adjacency are established.
	hits = hits[:min(len(hits), 512)]
	room := limit - count(prefix)
	for speaker := range sources {
		if !participants[speaker] {
			room /= 2
			break
		}
	}
	turns := adjacentTurns(hits, positions, sources, room, count)
	prefix = fitTurns(prefix, turns, limit, count)
	return passages(prefix, hits, extra, byID, sources, limit, count)
}

// Remove complete speakers from the remaining sources.
func completeSources(hits []candidate, sources map[string][]Message, limit int, count func(string) int) string {
	var prefix string
	for _, h := range hits {
		s := h.message.Speaker
		rows, ok := sources[s]
		if !ok || len(rows) == 0 {
			continue
		}
		sources[s] = nil
		size := 0
		for _, m := range rows {
			size += count(m.Text)
			if size > limit/16 {
				break
			}
		}
		if size > limit/16 {
			continue
		}
		slices.SortFunc(rows, chronological)
		block := renderMessages(rows)
		next := prefix + "Complete source in this scope (" + s + "):\n" + block
		if count(block) <= limit/16 && count(next) <= limit/8 {
			prefix = next
			delete(sources, s)
		}
	}
	return prefix
}

func adjacentTurns(hits []candidate, positions map[int]*candidate, sources map[string][]Message, room int, count func(string) int) []Message {
	var turns []Message
	days := make(map[string]bool)
	for _, h := range hits {
		if room <= 0 {
			break
		}
		for pos := h.position - 1; pos <= h.position+1; pos++ {
			n := positions[pos]
			if n == nil || n.stream != h.stream {
				continue
			}
			delete(positions, pos)
			m := n.message
			if _, ok := sources[m.Speaker]; !ok {
				continue
			}
			day := m.At.Format(time.DateOnly)
			size := count(m.Speaker + ": " + m.Text + "\n")
			if !days[day] {
				size += count("[" + day + "]\n")
			}
			if size <= room {
				turns = append(turns, m)
				days[day] = true
				room -= size
			}
		}
	}
	slices.SortFunc(turns, chronological)
	return turns
}

func passages(prefix string, hits []candidate, extra [][]candidate, byID map[string]*candidate, sources map[string][]Message, limit int, count func(string) int) string {
	remaining := limit - count(prefix)
	// Alternate original and rewritten hits, retaining only original snapshot rows.
	type page struct {
		rows []*candidate
		line string
	}
	pages := make(map[string]page)
	var order []string
	add := func(id string) {
		h := byID[id]
		if h == nil {
			return
		}
		delete(byID, id)
		if _, ok := sources[h.message.Speaker]; !ok {
			return
		}
		p := pages[h.stream]
		rows := append(slices.Clone(p.rows), h)
		slices.SortFunc(rows, func(a, b *candidate) int { return cmp.Compare(a.position, b.position) })
		text := rows[0].message.Text
		for _, r := range rows[1:] {
			text = joinPassages(text, r.message.Text)
		}
		line := fmt.Sprintf("%s [%s]: %s\n", h.message.Speaker, h.stream, text)
		cost := count(line) - count(p.line)
		if cost <= remaining {
			if len(p.rows) == 0 {
				order = append(order, h.stream)
			}
			pages[h.stream] = page{rows, line}
			remaining -= cost
		}
	}
	for i, h := range hits {
		add(h.message.ID)
		if len(extra) > 0 {
			list := extra[i%len(extra)]
			if j := i / len(extra); j < len(list) {
				add(list[j].message.ID)
			}
		}
		if remaining < 12 {
			break
		}
	}
	for _, stream := range order {
		prefix += pages[stream].line
	}
	for len(order) > 0 && count(prefix) > limit {
		last := order[len(order)-1]
		prefix = strings.TrimSuffix(prefix, pages[last].line)
		order = order[:len(order)-1]
	}
	return prefix
}

func chronological(a, b Message) int {
	return cmp.Or(a.At.Compare(b.At), strings.Compare(a.ID, b.ID))
}

func joinPassages(a, b string) string {
	left, right := strings.Fields(a), strings.Fields(b)
	for n := min(len(left), len(right)); n > 1; n-- {
		if slices.Equal(left[len(left)-n:], right[:n]) {
			return strings.Join(append(left, right[n:]...), " ")
		}
	}
	return a + " … " + b
}
