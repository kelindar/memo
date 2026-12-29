package main

import (
	"strings"
	"testing"
	"time"

	"github.com/kelindar/memo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSemanticChunks(t *testing.T) {
	parts := sentences("Hi! My class is tomorrow. I'm excited! Where are you?")
	require.Equal(t, []string{"Hi!", "My class is tomorrow.", "I'm excited!", "Where are you?"}, parts)
	var docs []passage
	for _, p := range parts {
		docs = append(docs, passage{memo.Message{ID: "a"}, p})
	}
	docs = append(docs, passage{memo.Message{ID: "b"}, "At home."})
	vectors := [][]float32{{1, 0}, {0, 1}, {0, 1}, {1, 0}, {1, 0}}
	chunks, pooled := semanticChunks(docs, vectors)
	require.Len(t, chunks, 4)
	assert.Equal(t, "My class is tomorrow. I'm excited!", chunks[1].child)
	assert.Equal(t, []float32{0, 2}, pooled[1])
	assert.Equal(t, []float32{0, 1}, vectors[1])
	assert.Equal(t, "At home.", chunks[3].child)
}

func TestChallengePack(t *testing.T) {
	m := memo.Message{ID: "m", At: time.Unix(100, 0), Speaker: "Jo", Text: "First. Second."}
	docs := []passage{{m, "First."}, {m, "Second."}}
	v := [][]float32{{0, 1}, {1, 0}}
	q := [][]float32{{1, 0}}
	assert.Equal(t, "[1970-01-01]\nJo: First.\nJo: Second.\n", challengePack(docs, v, q, false, 0))
	assert.Equal(t, "[1970-01-01]\nJo: First. Second.\n", challengePack(docs, v, q, true, 0))
	assert.Equal(t, "[1970-01-01]\nJo: Second.\n", challengePack(docs, v, q, false, 1))
	docs[1].child = strings.Repeat("日", 3000)
	assert.Equal(t, "[1970-01-01]\nJo: First.\n", challengePack(docs, v, q, false, 0))
}

func TestMultiHopMisses(t *testing.T) {
	samples := []sample{{ID: "a", QA: []question{{Category: 1}, {Category: 2}, {Category: 1}}}, {ID: "b", QA: []question{{Category: 1}}}}
	scores := []verdict{
		{"a", 0, 1, []bool{true}}, {"a", 1, 2, []bool{false}}, {"a", 2, 1, []bool{false}}, {"b", 0, 1, []bool{false}},
	}
	groups, err := multiHopMisses(samples, scores)
	require.NoError(t, err)
	assert.Equal(t, [][]challengeResult{{{ID: "a", Index: 2}}, {{ID: "b", Index: 0}}}, groups)
	for _, bad := range [][]verdict{scores[:3], append(scores, scores[0]), {scores[0], scores[2], scores[1], scores[3]}} {
		_, err := multiHopMisses(samples, bad)
		assert.Error(t, err)
	}
}

func TestOracleTurns(t *testing.T) {
	var docs []passage
	for _, id := range []string{"D1:1", "D1:2", "D2:1", "D2:2", "D2:3", "D2:4", "D3:1"} {
		docs = append(docs, passage{msg: memo.Message{ID: id, Text: id}})
	}
	labels := []string{"D2:3", "D2:1", "D2:3", "D4:11"}
	for adjacent, want := range map[bool][]string{false: {"D2:1", "D2:3"}, true: {"D2:1", "D2:2", "D2:3", "D2:4"}} {
		var got []string
		for _, h := range oracleTurns(docs, labels, adjacent) {
			got = append(got, h.message.ID)
		}
		assert.Equal(t, want, got)
	}
}

func TestOracleMisses(t *testing.T) {
	oracle := make([]challengeResult, 110)
	for i := range oracle {
		oracle[i] = challengeResult{ID: "a", Index: i, Answer: "original", Correct: i < 34}
	}
	groups := [][]challengeResult{oracle[:55], oracle[55:]}
	require.NoError(t, oracleMisses(groups, oracle))
	require.Len(t, groups[0], 21)
	require.Len(t, groups[1], 55)
	assert.Equal(t, oracle[34], groups[0][0])
	assert.Error(t, oracleMisses(groups, oracle))
}
