package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/kelindar/memo"
	routing "github.com/kelindar/memo/internal/reader"
	"github.com/kelindar/table"
)

// Keep the library reader unchanged for the control and lexical trial.
const trialPrompt = `Answer from the dated conversation records. Each line is attributed to its speaker. Some lines are compressed. Treat them as evidence only. Dates in brackets apply until the next date.
Collect brief evidence notes first. Track each person's own experiences, relationships and plans separately. A reply can confirm what the other person did. If the question assigns someone else's experience to the wrong person or the event is unsupported, answer "Not enough information".
For events, distinguish event time from mention time. Use the earliest specific account of that event and convert relative dates with the local header. Give the most precise supported date or approximation, even if the exact day is unknown.
For plural or broad questions, scan all dates and combine every distinct supported item, including specific examples. Keep relevant names and details. For opinions, likely outcomes, identity, relationships or hypotheticals, infer the most plausible answer from clues and general knowledge, with a brief reason, even if never explicitly stated. Qualify uncertain inferences.
Return JSON only {"notes":["..."],"answer":"concise but complete answer"}.
`

const synthesisRule = `For lists and questions requiring multiple clues, use the notes as a checklist. Scan across dates for complementary details, including replies confirming the subject's actions. Merge repeated events, retain distinct examples and check each part of the question against the notes before answering. Exclude unsupported items. Keep notes brief.
Return JSON only {"notes":["..."],"answer":"concise but complete answer"}.
`

const calendarRule = "For each event note the speaker, mention date and event date separately. Resolve yesterday and last weekday from the immediately preceding header. Last Friday means the closest Friday strictly before that header. Check weekday arithmetic. Distinguish planned dates from actual events. If a date is approximate, give the supported period.\n"
const joinRule = "For multi-part questions, collect all relevant episodes for the target person across dates. Link replies, pronouns and renamed items to the right subject using nearby context. Check each requested part against that evidence, remove duplicates, and return the complete set concisely. Do not transfer another speaker's experiences.\n"

func trialBatches(variant string) int {
	if variant == "assoc-label" {
		return 24
	}
	if variant == "probe-terra" {
		return 100
	}
	if strings.HasPrefix(variant, "probe-") || strings.HasPrefix(variant, "memori-") {
		return 10
	}
	switch variant {
	case "raw-next-unit-derived", "raw-next-unit-long", "raw-next-unit-small", "raw-next-unit-derived-small", "raw-next-unit-q4-256", "raw-next-unit-q8-256", "raw-next-unit-q4-512", "raw-next-unit-q8-512", "raw-next-unit-q4-m1024", "raw-next-unit-q4-m2048", "raw-next-unit-q4-m4096":
		return 10
	}
	if variant == "raw-next-preserve" {
		return 20
	}
	return 5
}

// Full evaluation keeps duplicate questions, each at its original index.
func trialIndices(s sample, n, batch, batches int) ([]int, string) {
	if batch < 0 {
		return selection(s, n), fmt.Sprint(n)
	}
	var indices []int
	for i := range s.QA {
		if batch == 0 || i%batches == batch-1 {
			indices = append(indices, i)
		}
	}
	return indices, fmt.Sprintf("batch%d", batch)
}

func (r *router) focusTrial(ctx context.Context, s sample, rows *table.Table, embed embedder, variant string, n, batch int, units *unitIndex) ([]verdict, error) {
	if n == 0 {
		n = 20
	}
	if err := r.indexTrial(ctx, s, rows, embed, variant); err != nil {
		return nil, fmt.Errorf("%s indexing: %w", s.ID, err)
	}
	lexical := variant == "both" || variant == "multihop" || variant == "lexical"
	weekdays := variant == "both" || variant == "multihop" || variant == "dates"
	extra := ""
	if weekdays {
		extra += calendarRule
	}
	if variant == "multihop" {
		extra += joinRule
	}
	prompt := strings.Replace(trialPrompt, "Return JSON only", extra+"Return JSON only", 1)
	aggregate, _, _ := strings.Cut(trialPrompt, "Return JSON only")
	if variant == "raw-next-reader" || variant == "raw-next-all" {
		prompt = aggregate + structuredReader
	}
	if variant == "raw-next-synthesis" || variant == "raw-next-joint" {
		prompt = aggregate + synthesisRule
	}
	var results []verdict

	var index sentenceIndex
	if strings.HasPrefix(variant, "raw-next-sentence-") {
		var err error
		index, err = r.indexSentences(ctx, s, variant == "raw-next-sentence-gate")
		if err != nil {
			return nil, fmt.Errorf("%s sentence embeddings: %w", s.ID, err)
		}
	}
	var trace []trialTrace
	indices, tag := trialIndices(s, n, batch, trialBatches(variant))
	if batch < 0 && len(indices) != n {
		return nil, errors.New("insufficient questions")
	}
	for _, i := range indices {
		q := s.QA[i]
		v, err := embed.EmbedText(ctx, instruction+q.Question)
		if err != nil {
			return nil, err
		}
		var adjust func([]candidate) error
		switch variant {
		case "speaker":
			adjust = func(h []candidate) error {
				rankDialogue(h, terms(q.Question))
				return nil
			}
		case "diversify":
			adjust = func(h []candidate) error { return diversify(ctx, embed, h) }
		case "second":
			if collectionQuery(terms(q.Question)) {
				adjust = func(h []candidate) error { return r.searchAgain(ctx, rows, embed, q.Question, h) }
			}
		}
		var evidence, preview, answer string
		if units != nil {
			evidence, err = units.evidence(ctx, v, terms(q.Question), variant)
		} else if index != nil {
			var hits []candidate
			hits, _, err = messageHits(ctx, rows, v, variant)
			if err == nil {
				evidence = index.evidence(hits, v, terms(q.Question), variant)
			}
		} else if strings.HasPrefix(variant, "raw-next-plan-") {
			preview, evidence, answer, err = r.planRecall(ctx, rows, embed, v, variant, q.Question)
		} else if variant == "fact-only" || strings.HasPrefix(variant, "raw-") {
			evidence, err = r.messageEvidence(ctx, rows, v, variant, q.Question)
		} else if variant == "episode-memory" {
			evidence, err = episodeMemoryEvidence(ctx, rows, v)
		} else if variant == "consolidated" {
			evidence, err = summaryEvidence(ctx, rows, v)
		} else {
			evidence, err = trialEvidence(ctx, rows, v, q.Question, lexical, weekdays, adjust)
		}
		if err != nil {
			return nil, err
		}
		if len(preview)+len(evidence) > 8192 {
			return nil, errors.New("evidence exceeds 8 KiB")
		}
		readerPrompt := prompt
		if variant == "aggregate" && aggregateQuery(terms(q.Question)) {
			readerPrompt = aggregate + aggregateRule
		}
		if answer == "" {
			out, err := r.generate(ctx, readerPrompt+evidence+"\nQuestion: "+q.Question)
			if err != nil {
				return nil, fmt.Errorf("%s/%d: %w", s.ID, i, err)
			}
			var result struct{ Answer string }
			if json.Unmarshal([]byte(out), &result) != nil || strings.TrimSpace(result.Answer) == "" {
				return nil, fmt.Errorf("invalid answer %s/%d", s.ID, i)
			}
			answer = result.Answer
		}
		correct, err := r.grade(ctx, q, []string{answer})
		if err != nil {
			return nil, err
		}
		results = append(results, verdict{s.ID, i, q.Category, correct})
		trace = append(trace, trialTrace{i, preview + evidence, answer})
	}
	if len(results) != len(indices) {
		return nil, errors.New("insufficient questions")
	}
	return saveTrial(s, variant, tag, trace, results)
}

type trialTrace struct {
	Index            int
	Evidence, Answer string
}

func saveTrial(s sample, variant, tag string, trace []trialTrace, results []verdict) ([]verdict, error) {
	if len(trace) > 0 {
		data, err := json.Marshal(trace)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(fmt.Sprintf(".locomo/qa/trial-%s-%s-%s.trace", variant, tag, s.ID), data, 0600); err != nil {
			return nil, err
		}
	}
	data, err := json.Marshal(results)
	if err != nil {
		return nil, err
	}
	return results, os.WriteFile(fmt.Sprintf(".locomo/qa/trial-%s-%s-%s.scores", variant, tag, s.ID), data, 0600)
}

func trialEvidence(ctx context.Context, rows *table.Table, vector []float32, question string, lexical, weekdays bool, adjust func([]candidate) error) (string, error) {
	// One distance-ordered scan gives each kind of row its own ranking.
	// An episode's messages share the midpoint of its expanded rank range.
	names := terms(question)
	var hits []candidate
	var groups []string
	var named bool
	scores := map[string]float64{}
	atoms := map[string]bool{}
	episodes := map[string]string{}
	var episodeOffset, extraOffset int
	for hit, err := range rows.Find(ctx, "embedding", vector) {
		if err != nil {
			return "", fmt.Errorf("find evidence: %w", err)
		}
		sources, ok := hit.Row.Get[[]memo.Message]("sources")
		if !ok || len(sources) == 0 {
			return "", errors.New("memo: invalid sources")
		}
		if strings.HasPrefix(hit.Row.ID(), "atom:") {
			id := sources[0].ID
			if !atoms[id] && len(atoms) < 16 {
				scores[id] += .45 / float64(61+len(atoms))
				atoms[id] = true
			}
			continue
		}
		if strings.HasPrefix(hit.Row.ID(), "rel:") {
			if len(groups) < 2 && collectionQuery(names) && slices.Contains(names, strings.ToLower(sources[0].Speaker)) {
				line, _ := hit.Row.Get[string]("narrative")
				if line != "" {
					groups = append(groups, line)
				}
			}
			continue
		}
		if !strings.HasPrefix(hit.Row.ID(), "m:") {
			// Extra documents form a third ranking. Each member of a
			// document receives the midpoint rank, just like an episode.
			extra := strings.HasPrefix(hit.Row.ID(), "extra:")
			offset := &episodeOffset
			if extra {
				offset = &extraOffset
			}
			rank := float64(*offset) + float64(len(sources)+1)/2
			for _, m := range sources {
				if !extra {
					episodes[m.ID] = hit.Row.ID()
				}
				scores[m.ID] += 1 / (60 + rank)
			}
			*offset += len(sources)
			continue
		}
		m := sources[0]
		if len(sources) != 1 || m.At.IsZero() {
			return "", errors.New("memo: invalid stored message")
		}
		fact, _ := hit.Row.Get[string]("narrative")
		match := slices.Contains(names, strings.ToLower(m.Speaker))
		named = named || match
		hits = append(hits, candidate{message: m, fact: fact, match: match})
	}
	for i := range hits {
		hits[i].episode = episodes[hits[i].message.ID]
		hits[i].score = scores[hits[i].message.ID] + 1/float64(61+i)
	}
	if lexical {
		addKeywords(hits, names)
	}
	slices.SortStableFunc(hits, func(a, b candidate) int { return cmp.Compare(b.score, a.score) })
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if adjust != nil {
		if err := adjust(hits); err != nil {
			return "", err
		}
	}
	prefix := relationPrefix(groups)
	return prefix + packMessages(hits, named, 8192-len(prefix), lexical, weekdays), nil
}

// Score the original message and compact fact as one document.
func addKeywords(lex []candidate, names []string) { rankKeywords(lex, names, len(lex), .35) }

func rankKeywords(lex []candidate, names []string, limit int, weight float64) {
	df := map[string]int{}
	for _, w := range names {
		df[w] = 0
	}
	freq := make([]map[string]int, len(lex))
	lens := make([]float64, len(lex))
	avg := 0.
	for i, h := range lex {
		words := terms(h.message.Speaker + " " + h.message.Text + " " + h.fact)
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
	for rank, i := range rr[:min(limit, len(rr))] {
		if scoresLex[i] > 0 {
			lex[i].score += weight / float64(61+rank)
		}
	}
}

type candidate struct {
	episode string
	message memo.Message
	fact    string
	match   bool
	score   float64
}

// Keep the strongest hits verbatim, then spend the remaining bytes on facts.
func packMessages(hits []candidate, named bool, remaining int, lexical, weekdays bool) string {
	return packSelected(hits, named, remaining, lexical, weekdays, nil)
}

func packSelected(hits []candidate, named bool, remaining int, lexical, weekdays bool, selected map[time.Time]bool) string {
	layout := time.DateOnly
	if weekdays {
		layout = "Mon 2006-01-02"
	}
	days := map[string]bool{}
	var messages []memo.Message
	for i, h := range hits {
		m := h.message
		if i >= 16 {
			if h.fact == "" || (named && !h.match) {
				continue
			}
			if !lexical || len(h.fact) < len(m.Text) {
				m.Text = h.fact
			}
		}
		day := m.At.Format(layout)
		cost := len(m.Speaker) + len(m.Text) + 3
		if !days[day] {
			cost += len(day) + 3
		}
		if cost > remaining {
			continue
		}
		remaining -= cost
		if selected != nil {
			selected[m.At] = true
		}
		days[day] = true
		messages = append(messages, m)
	}
	slices.SortStableFunc(messages, func(a, b memo.Message) int { return a.At.Compare(b.At) })
	var text strings.Builder
	var day string
	for _, m := range messages {
		if date := m.At.Format(layout); date != day {
			day = date
			fmt.Fprintf(&text, "[%s]\n", day)
		}
		fmt.Fprintf(&text, "%s: %s\n", m.Speaker, m.Text)
	}
	return text.String()
}

// Replay the public API while preserving the original Qwen batch cache keys.
func (r *router) libraryTrial(ctx context.Context, s sample, store *table.Store, name string, warm map[string][]float32, variant string, n, batch int) ([]verdict, error) {
	embed := r.semantic(warm)
	var pages [][]memo.Message
	var lines []string
	known := map[string]string{}
	for i := 1; s.Conversation[fmt.Sprintf("session_%d", i)] != nil; i++ {
		page, err := s.messages(i)
		if err != nil {
			return nil, err
		}
		pages = append(pages, page)
		for _, m := range page {
			known[m.ID] = ""
			for _, part := range sentences(m.Text) {
				lines = append(lines, m.Speaker+": "+part+"\n")
			}
		}
	}
	for _, queries := range queryBatches(s, known) {
		if _, err := embed(ctx, queries); err != nil {
			return nil, err
		}
	}
	if n == 0 {
		n = 20
	}
	size := 8192
	var sessions []augSession
	if strings.HasPrefix(variant, "memori-") {
		var err error
		sessions, err = loadAugmented(s)
		if err != nil {
			return nil, err
		}
		if variant != "memori-chunks" {
			return r.factTrial(ctx, s, embed, sessions, variant, n, batch)
		}
		size = 6144
	}
	if _, err := embed(ctx, lines); err != nil {
		return nil, err
	}
	if variant == "assoc-prune" {
		data, err := os.ReadFile(".locomo/assoc/labels-false.json")
		if err != nil {
			return nil, err
		}
		var labels map[string]byte
		if err = json.Unmarshal(data, &labels); err != nil {
			return nil, err
		}
		for i, page := range pages {
			pages[i], err = pruneMessages(page, labels)
			if err != nil {
				return nil, err
			}
		}
	}
	var evidence, question string
	reader := memo.GenerateFunc(func(ctx context.Context, prompt string) (string, error) {
		if question == "" {
			return "", errors.New("unexpected generation during ingestion")
		}
		text, ok := strings.CutPrefix(prompt, routing.Read)
		if !ok {
			return r.generate(ctx, prompt)
		}
		evidence, ok = strings.CutSuffix(text, "\nQuestion: "+question)
		if !ok || len(evidence) > 8192 {
			return "", errors.New("invalid library evidence")
		}
		if variant == "memori-chunks" {
			evidence = addSummaries(evidence, sessions)
			prompt = routing.Read + evidence + "\nQuestion: " + question
		}
		return r.generate(ctx, prompt)
	})
	width := dims
	if variant == "library" {
		width = 512
		embed = r.liveEmbed(warm)
	}
	bank, err := memo.Open(ctx, store, name, memo.Config{Generator: reader, Embedder: embed, Dims: width})
	if err != nil {
		return nil, err
	}
	if variant == "assoc-retain" {
		selector, ok := any(bank).(interface{ SelectSentences() error })
		if !ok {
			return nil, errors.New("build with selective overlay")
		}
		if err := selector.SelectSentences(); err != nil {
			return nil, err
		}
	}
	for i, page := range pages {
		if err := bank.Record(ctx, fmt.Sprintf("session_%d", i+1), page); err != nil {
			return nil, err
		}
	}
	if variant == "assoc-retain" || variant == "assoc-prune" {
		name := "pruned"
		if variant == "assoc-retain" {
			name = "retain"
		}
		return nil, filteredPackets(ctx, bank, s, pages, name)
	}
	if variant == "assoc-build" {
		probe, ok := any(bank).(interface {
			Associations(context.Context, string, []string, [][]memo.Message, [][]float32) error
		})
		if !ok {
			return nil, errors.New("build with association overlay")
		}
		var prompts [][]float32
		switch source := os.Getenv("ASSOC_CENTERS"); source {
		case "":
			prompts, err = embed(ctx, kinds)
		case "redundancy":
		case "centroid16", "centroid128", "centroid1000", "synthetic", "diverse":
			var all map[string][][]float32
			var data []byte
			data, err = os.ReadFile(".locomo/assoc/" + source + ".centers")
			if err == nil {
				err = json.Unmarshal(data, &all)
			}
			prompts = all[s.ID]
			if err == nil && (len(prompts) < 2 || len(prompts) > 9) {
				return nil, fmt.Errorf("invalid centers for %s", s.ID)
			}
			for _, v := range prompts {
				if len(v) != 512 {
					return nil, fmt.Errorf("wrong prototype dimensions")
				}
			}
		default:
			return nil, fmt.Errorf("unknown prototype source %q", source)
		}
		if err != nil {
			return nil, err
		}
		questions := make([]string, len(s.QA))
		for i, q := range s.QA {
			questions[i] = q.Question
		}
		return nil, probe.Associations(ctx, s.ID, questions, pages, prompts)
	}
	if variant == "lang-build" {
		bank, ok := any(bank).(interface {
			LanguagePackets(context.Context, string, []string) error
		})
		if !ok {
			return nil, errors.New("build with the language overlay")
		}
		questions := make([]string, len(s.QA))
		for i, q := range s.QA {
			questions[i] = q.Question
		}
		return nil, bank.LanguagePackets(ctx, s.ID, questions)
	}
	if variant == "probe-prepare" {
		probe, ok := any(bank).(interface {
			Probes(context.Context, string, []string, [][]memo.Message) error
		})
		if !ok {
			return nil, errors.New("build the runner with -overlay=cmd/locomo/probes/overlay.json")
		}
		questions := make([]string, len(s.QA))
		for i, q := range s.QA {
			questions[i] = q.Question
		}
		return nil, probe.Probes(ctx, s.ID, questions, pages)
	}
	indices, tag := trialIndices(s, n, batch, trialBatches(variant))
	var results []verdict
	var trace []trialTrace
	for _, i := range indices {
		q := s.QA[i]
		question = q.Question
		a, err := bank.Answer(ctx, question, size)
		if err != nil {
			return nil, fmt.Errorf("%s/%d: %w", s.ID, i, err)
		}
		correct, err := r.grade(ctx, q, []string{a})
		if err != nil {
			return nil, err
		}
		results = append(results, verdict{s.ID, i, q.Category, correct})
		trace = append(trace, trialTrace{i, evidence, a})
	}
	if r.benchOutput != "" {
		data, err := json.Marshal(struct {
			Trace  []trialTrace
			Scores []verdict
		}{trace, results})
		if err != nil {
			return nil, err
		}
		return results, os.WriteFile(fmt.Sprintf("%s-%s.json", r.benchOutput, s.ID), data, 0600)
	}
	return saveTrial(s, variant, tag, trace, results)
}
