package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/kelindar/memo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSources(t *testing.T) {
	at := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	a := memo.Message{ID: "1", At: at, Speaker: "A", Text: "one"}
	b := memo.Message{ID: "2", At: at.Add(time.Hour), Speaker: "B", Text: "two"}
	c := memo.Message{ID: "3", At: at.AddDate(0, 0, 1), Speaker: "A", Text: "three"}
	big := memo.Message{ID: "4", Text: strings.Repeat("日", 13000)}
	episodes := []memo.Episode{
		{Messages: []memo.Message{a, c}},
		{Messages: []memo.Message{big}},
		{Messages: []memo.Message{b}},
	}
	dates := map[string]string{"1": "2026-01-01", "2": "2026-01-01", "3": "2026-01-02", "4": "2026-01-01"}
	got, err := sources(evidence(episodes, nil, false), dates, 36*1024, nil)
	require.NoError(t, err)
	assert.Equal(t, "[2026-01-01]\nA: one\nB: two\n[2026-01-02]\nA: three\n", got)
	_, err = sources(evidence([]memo.Episode{{}}, nil, false), dates, 36*1024, nil)
	assert.ErrorContains(t, err, "missing original messages")
}

func TestPack(t *testing.T) {
	dates := map[string]string{"a": "2026-01-01", "b": "2026-01-02"}
	seq := func(yield func(memo.Episode, error) bool) {
		if !yield(memo.Episode{Narrative: strings.Repeat("日", budget), Sources: []string{"a", "b"}}, nil) {
			return
		}
		t.Error("read past budget")
	}
	text, err := pack(seq, dates)
	require.NoError(t, err)
	assert.True(t, utf8.ValidString(text))
	assert.True(t, strings.HasPrefix(text, "[2026-01-01 to 2026-01-02] "))
	assert.LessOrEqual(t, len(text), budget)
	assert.Greater(t, len(text), budget-3)
}

func TestControlledWindows(t *testing.T) {
	dates := map[string]string{"a": "2026-02-01", "b": "2026-02-02", "c": "2026-02-03"}
	start := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	turns := map[string]memo.Message{
		"a": {ID: "a", Speaker: "A", Text: "first", At: start},
		"b": {ID: "b", Speaker: "B", Text: "second", At: start.AddDate(0, 0, 1)},
		"c": {ID: "c", Speaker: "C", Text: "third", At: start.AddDate(0, 0, 2)},
	}
	var hits []memo.Episode
	for _, id := range []string{"c", "a", "b"} {
		m := turns[id]
		hits = append(hits, memo.Episode{Start: m.At, Narrative: m.Text, Sources: []string{id}, Messages: []memo.Message{m}})
	}
	seq := evidence(hits, nil, false)
	text, err := summaries(seq, dates, 48)
	require.NoError(t, err)
	assert.Equal(t, "[2026-02-01] first\n[2026-02-03] third\n", text)
	for _, index := range []map[string]memo.Message{nil, turns} {
		text, err := sources(seq, dates, 44, index)
		require.NoError(t, err)
		assert.Equal(t, "[2026-02-01]\nA: first\n[2026-02-03]\nC: third\n", text)
	}
	assert.Equal(t, "episodes", qaName("episodes", 0))
	assert.Equal(t, "episodes-4kib", qaName("episodes", 4))
}

func TestHybrid(t *testing.T) {
	at := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	turns := map[string]memo.Message{}
	dates := map[string]string{}
	for i, id := range []string{"a", "b", "c", "d"} {
		turns[id] = memo.Message{ID: id, Speaker: "S", Text: id, At: at.Add(time.Duration(i))}
		dates[id] = "2025-01-01"
	}
	raw := []memo.Episode{{Sources: []string{"b"}}, {Sources: []string{"c"}}}
	grouped := []memo.Episode{{Messages: []memo.Message{turns["a"], turns["b"]}}, {Messages: []memo.Message{turns["d"]}}}
	for _, tc := range []struct {
		name       string
		raw, group []memo.Episode
		want       string
	}{
		{"overlap", raw, grouped, "S: a\nS: b\nS: c\n"},
		{"no turns", nil, grouped, "S: a\nS: b\nS: d\n"},
		{"no groups", raw, nil, "S: b\nS: c\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seq := interleave(evidence(tc.raw, nil, false), evidence(tc.group, nil, false))
			got, err := sources(seq, dates, 54, turns)
			require.NoError(t, err)
			assert.Equal(t, "[2025-01-01]\n"+tc.want, got)
		})
	}
}

func TestFusion(t *testing.T) {
	turns := []memo.Episode{{Sources: []string{"a"}}, {Sources: []string{"b"}}, {Sources: []string{"c"}}}
	groups := []memo.Episode{{Sources: []string{"c", "b"}}, {Sources: []string{"d", "e", "a"}}}
	var ids []string
	for e, err := range fuseMessages(evidence(turns, nil, false), evidence(groups, nil, false)) {
		require.NoError(t, err)
		ids = append(ids, e.Sources...)
	}
	// Both members of the first group get the same episode score.
	assert.Equal(t, []string{"b", "c", "a", "d", "e"}, ids)
}

func TestCombined(t *testing.T) {
	at := time.Unix(0, 0)
	dates := map[string]string{"a": "2026-01-01", "b": "2026-01-01"}
	actions := map[string]memo.Message{
		"a": {ID: "a", Speaker: "action", Text: "earlier", At: at},
		"b": {ID: "b", Speaker: "action", Text: "duplicate", At: at.Add(time.Second)},
	}
	groups := []memo.Episode{{Messages: []memo.Message{{ID: "b", Speaker: "tool", Text: "result", At: at.Add(time.Second)}}}}
	hits := []memo.Episode{{Sources: []string{"b"}}, {Sources: []string{"a"}}}
	for _, limit := range []int{26, 55} {
		seq := interleave(evidence(groups, nil, false), evidence(hits, nil, false))
		got, err := sources(seq, dates, limit, actions)
		require.NoError(t, err)
		want := "[2026-01-01]\ntool: result\n"
		if limit == 55 {
			want = "[2026-01-01]\naction: earlier\ntool: result\n"
		}
		assert.Equal(t, want, got)
	}
}

func TestDecisionOrder(t *testing.T) {
	rows := []memo.Episode{{Sources: []string{"a"}}, {Sources: []string{"b"}}, {Sources: []string{"c"}}}
	var d decision
	require.NoError(t, json.Unmarshal([]byte(`[{"name":"m2","probability":0.9},{"name":"m1","probability":0.2},{"name":"m0","probability":0.2}]`), &d.Answers))
	require.NoError(t, d.order(rows))
	assert.Equal(t, []string{"c", "a", "b"}, []string{rows[0].Sources[0], rows[1].Sources[0], rows[2].Sources[0]})
	d.Answers[0].Name = "m1"
	assert.Error(t, d.order(rows))
	d.Answers[0].Probability = nil
	assert.Error(t, d.order(rows))
}

func TestContextHints(t *testing.T) {
	t.Chdir(t.TempDir())
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	input := []memo.Message{{Speaker: "Jo", Text: "My sister is in Rome.", At: at}, {Speaker: "Jo", Text: "She left yesterday.", At: at}}
	cached(t, hintPrompt+"Thursday 2026-01-01\n1. Jo: My sister is in Rome.\n2. Jo: She left yesterday.\n", `{"2":"Jo's sister left on 2025-12-31"}`)
	got, err := new(router).contextualize(t.Context(), input)
	require.NoError(t, err)
	assert.Equal(t, []string{"Jo: My sister is in Rome.\n", "Jo: She left yesterday.\nContext: Jo's sister left on 2025-12-31"}, got)
	assert.Equal(t, "She left yesterday.", input[1].Text)
}

func TestDistilled(t *testing.T) {
	t.Chdir(t.TempDir())
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	page := []memo.Message{
		{ID: "a", Speaker: "Jo", At: at, Text: "Hello!"},
		{ID: "b", Speaker: "Bo", At: at.Add(time.Second), Text: "I went to Rome yesterday!"},
	}
	cached(t, factPrompt+"Thursday 2026-01-01\n1. Jo: Hello!\n2. Bo: I went to Rome yesterday!\n", `{"2":"Rome on Dec 31."}`)
	facts, err := new(router).pageNotes(t.Context(), page, factPrompt)
	require.NoError(t, err)
	hits := []memo.Episode{{Sources: []string{"a"}}, {Sources: []string{"b"}}}
	turns := map[string]memo.Message{}
	for i, m := range page {
		m.Text = facts[i+1]
		turns[m.ID] = m
	}
	dates := map[string]string{"a": "2026-01-01", "b": "2026-01-01"}
	want := "[2026-01-01]\nBo: Rome on Dec 31.\n"
	got, err := sources(evidence(hits, nil, false), dates, len(want), turns)
	require.NoError(t, err)
	assert.Equal(t, want, got)
	got, err = sources(evidence(hits, nil, false), dates, len(want)-1, turns)
	require.NoError(t, err)
	assert.Empty(t, got)
}
