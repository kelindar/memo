package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kelindar/memo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEvidence(t *testing.T) {
	known := map[string]bool{"D1:1": true, "D1:2": true}
	q := question{Category: 1, Evidence: []string{"D1:1; D1:2", "D1:1"}}
	assert.Equal(t, []string{"D1:1", "D1:2"}, q.labels(known))
	q.Category = 5
	assert.Empty(t, q.labels(known))
	q.Category = 1
	for _, bad := range []string{"D", "D1:3", "D:11:26"} {
		q.Evidence = []string{"D1:1", bad}
		assert.Empty(t, q.labels(known))
	}
}

func TestScores(t *testing.T) {
	var m metrics
	m.score(nil, nil)
	m.score([]string{"a", "b"}, [][]string{{"z"}, {"a", "a"}, {"a"}, nil, nil, {"b"}})
	assert.Equal(t, 1, m.skipped)
	assert.Equal(t, 1, m.questions)
	assert.Equal(t, [3]float64{0, .5, 1}, m.recall)
	assert.Equal(t, 0.5, m.rr)
	m.score([]string{"a", "b"}, [][]string{{"a", "b"}})
	assert.Equal(t, [3]float64{1, 1.5, 2}, m.recall)
}

func TestBudget(t *testing.T) {
	var m metrics
	err := m.measure([]string{"a", "b"}, func(yield func(memo.Episode, error) bool) {
		yield(memo.Episode{Narrative: strings.Repeat("x", budget), Sources: []string{"a"}}, nil)
		yield(memo.Episode{Narrative: "extra", Sources: []string{"b"}}, nil)
	})
	require.NoError(t, err)
	assert.Equal(t, 0.5, m.coverage)
	assert.Equal(t, 1.0, m.recall[1])
}

func TestSession(t *testing.T) {
	s := sample{Conversation: map[string]json.RawMessage{
		"session_1_date_time": json.RawMessage(`"1:56 pm on 8 May, 2023"`),
		"session_1":           json.RawMessage(`[{"dia_id":"D1:1","speaker":"A","text":"one"},{"dia_id":"D1:2","speaker":"B","text":"two"}]`),
	}}
	msgs, err := s.messages(1)
	require.NoError(t, err)
	require.Len(t, msgs, 2)
	assert.Equal(t, "D1:1", msgs[0].ID)
	assert.Equal(t, 13, msgs[0].At.Hour())
	assert.True(t, msgs[0].At.Before(msgs[1].At))
	vectors, err := embed(t.Context(), []string{"One two", "two ONE."})
	require.NoError(t, err)
	require.Len(t, vectors, 2)
	assert.Equal(t, vectors[0], vectors[1])
}

func TestTranscriptCaptions(t *testing.T) {
	s := sample{Conversation: map[string]json.RawMessage{
		"session_1":           json.RawMessage(`[{"text":"Look.","blip_caption":" a tree "},{"text":"Nice."}]`),
		"session_1_date_time": json.RawMessage(`"3:04 pm on 2 January, 2023"`),
	}}
	t.Run("supplied captions", func(t *testing.T) {
		m, err := s.transcript(1, true)
		require.NoError(t, err)
		require.Len(t, m, 2)
		assert.Equal(t, "Look. [Image caption: a tree]", m[0].Text)
		assert.Equal(t, "Nice.", m[1].Text)
	})
	t.Run("default text only", func(t *testing.T) {
		plain, err := s.messages(1)
		require.NoError(t, err)
		require.Len(t, plain, 2)
		assert.Equal(t, "Look.", plain[0].Text)
	})
}
