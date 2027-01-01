package memo

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/kelindar/memo/internal/reader"
)

// Context returns one evidence packet without generation. The default
// is 8 KiB. Small sources can appear in full, so isolate access scopes by bank.
func (b *Bank) Context(ctx context.Context, question string, opts ...Option) (string, error) {
	q, err := b.prepare(ctx, question, opts)
	return q.Text, err
}

func (b *Bank) prepare(ctx context.Context, question string, opts []Option) (reader.Input, error) {
	var q reader.Input
	o, err := configure(b.defaults.Read(), opts)
	if err != nil {
		return q, err
	}
	if o.Store != nil || o.Generate != nil || o.Dimensions != 0 {
		return q, errors.New("memo: supply store, dimensions and generator at Open")
	}
	q.Question = question
	if !o.At.IsZero() {
		q.Date = o.At.Format(time.DateOnly)
	}
	hits, err := b.rank(ctx, question)
	if err != nil || len(hits) == 0 {
		return q, err
	}
	speakers := dialogueSpeakers(hits)
	var extra [][]candidate
	if len(o.Rewrites) > 0 && slices.ContainsFunc(hits, func(h candidate) bool { return !speakers[h.message.Speaker] }) {
		for _, phrase := range o.Rewrites {
			list, err := b.rank(ctx, phrase)
			if err != nil {
				return q, err
			}
			extra = append(extra, list)
		}
	}
	q.Evidence = prepare(hits, question, o, speakers, extra)
	if err := ctx.Err(); err != nil {
		return reader.Input{}, err
	}
	if o.Snapshot != nil {
		*o.Snapshot = q.Evidence
	}
	return q, nil
}

// Scale the short lookup window to the counter. Custom counters are
// intended for tokens. Byte budgets retain the original 8 KiB window.
func prepare(hits []candidate, question string, o options, speakers map[string]bool, extra [][]candidate) reader.Evidence {
	room, count := o.Limit, o.Count
	window, small := 8192, 2000
	if count == nil {
		window, small = room, 8192
		count = func(s string) int { return len(s) }
	}
	var r reader.Evidence
	first := make(map[string]string)
	for _, h := range hits[:min(3, len(hits))] {
		first[h.stream] = h.message.Speaker
	}
	names := make(map[string]bool)
	for _, h := range hits {
		name := h.message.Speaker
		if !speakers[name] {
			r.Documents = true
		}
		if previous, ok := first[h.stream]; ok && previous != name {
			r.PriorDialogue = true
		}
		name = strings.ToLower(name)
		if name != "" && !names[name] {
			names[name] = true
			r.Speakers = append(r.Speakers, name)
		}
	}
	slices.Sort(r.Speakers)
	if o.SinglePass {
		balance(hits, window)
		if r.Documents {
			return reader.Evidence{Text: evidence(hits, nil, speakers, room, count)}
		}
		return reader.Evidence{Text: fitTurns("", selectMeasured(hits, terms(question), room, count), room, count)}
	}
	if r.Documents {
		balanceMeasured(hits, room, count)
		for _, list := range extra {
			balanceMeasured(list, room, count)
		}
		r.Text = evidence(hits, extra, speakers, room, count)
		return r
	}

	size := 0
	for _, h := range hits[:min(16, len(hits))] {
		size += count(h.message.Text)
	}
	// Preserve both sides of short exchanges about a named speaker.
	lower := strings.ToLower(question)
	r.Compact = room <= small
	r.Attributed = (r.Compact || size <= small) && len(r.Speakers) > 1 && slices.ContainsFunc(r.Speakers, func(name string) bool { return strings.Contains(lower, name) })
	if r.Compact || r.Attributed {
		balance(hits, window)
		r.Text = fitTurns("", selectMeasured(hits, terms(question), room, count), room, count)
		return r
	}

	// A single well-separated match needs only a small context window.
	best, next, outside := 0., 0., 0.
	for _, h := range hits {
		if h.stream != hits[0].stream {
			outside = max(outside, h.chunkScore)
		}
		if h.chunkScore > best {
			next, best = best, h.chunkScore
		} else {
			next = max(next, h.chunkScore)
		}
	}
	if best >= .54 {
		limit := min(room, small)
		if next <= .9*best {
			room = limit
		} else if outside <= .9*best {
			if packet := completeSession(hits, limit, count); packet != "" {
				r.Text = packet
				return r
			}
		}
	}
	// If the first sixteen turns would overflow a small lookup, prioritize
	// complete short messages. Otherwise use the usual speaker-aware packing.
	if size > small {
		if room > small {
			if group := focusedSessions(hits); len(group) > 0 {
				r.Focused = packLong(group, room, small, count)
			}
		}
		r.Text = packLong(hits, room, small, count)
		if r.Focused != "" && (count(r.Text) <= small || r.Text == r.Focused) {
			r.Focused = ""
		}
	} else {
		balanceMeasured(hits, room, count)
		for i := range hits {
			preserveQuote(&hits[i], room/16, small/200, count)
		}
		r.Text = fitTurns("", selectMeasured(hits, terms(question), room, count), room, count)
	}
	r.Large = count(r.Text) > 2*small
	return r
}

func packLong(hits []candidate, room, small int, count func(string) int) string {
	balanceMeasured(hits, small, count)
	return fitTurns("", conciseTurns(hits, room, small, count), room, count)
}

// Focus on short sessions represented among the leading matches.
func focusedSessions(hits []candidate) []candidate {
	const limit = 32
	if len(hits) <= limit {
		return nil
	}
	streams := make(map[string]int)
	for _, h := range hits[:limit] {
		streams[h.stream] = 0
	}
	var group []candidate
	for _, h := range hits {
		if _, ok := streams[h.stream]; !ok {
			continue
		}
		streams[h.stream]++
		if streams[h.stream] > limit {
			return nil
		}
		group = append(group, h)
	}
	if len(group) == len(hits) {
		return nil
	}
	return group
}

// Keep titles and other quoted details when the matching excerpt is short.
func preserveQuote(h *candidate, share, short int, count func(string) int) {
	text := h.message.Text
	if !strings.ContainsFunc(text, openingQuote) {
		return
	}
	clip := h.excerpt()
	if clip != text && count(clip) <= short && count(text) <= share && strings.ContainsFunc(strings.Replace(text, clip, "", 1), openingQuote) {
		h.lo, h.hi = 0, 0 // Use the complete turn.
	}
}

func openingQuote(r rune) bool {
	return r == '"' || unicode.Is(unicode.Pi, r) || r == '「' || r == '『'
}

// Stop only when the top three hits agree and the entire session fits.
func completeSession(hits []candidate, limit int, count func(string) int) string {
	if len(hits) < 3 || hits[0].stream != hits[1].stream || hits[0].stream != hits[2].stream {
		return ""
	}
	var turns []Message
	for _, h := range hits {
		if h.stream == hits[0].stream {
			// Each attributed turn requires at least one token.
			if len(turns) >= limit {
				return ""
			}
			turns = append(turns, h.message)
		}
	}
	slices.SortStableFunc(turns, func(a, b Message) int { return a.At.Compare(b.At) })
	packet := renderMessages(turns)
	if count(packet) > limit {
		return ""
	}
	return packet
}

// Keep short turns intact at any rank. Use a chunk when the whole turn
// would consume more than one sixteenth of the small lookup window.
func conciseTurns(hits []candidate, room, small int, count func(string) int) []Message {
	var turns []Message
	days := map[string]bool{}
	for i, h := range hits {
		if room < 8 {
			break
		}
		m := h.message
		if i >= 3 && count(m.Text) > small/16 {
			m.Text = h.excerpt()
		}
		day := m.At.Format(time.DateOnly)
		cost := count(m.Speaker + ": " + m.Text + "\n")
		if !days[day] {
			cost += count("[" + day + "]\n")
		}
		if cost <= room {
			room -= cost
			days[day] = true
			turns = append(turns, m)
		}
	}
	slices.SortStableFunc(turns, func(a, b Message) int { return a.At.Compare(b.At) })
	return turns
}
