package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUngradedReview(t *testing.T) {
	t.Chdir(t.TempDir())
	x := retryInput{Q: question{Question: "Когда?"}, Complement: "в мае", Fusion: "3 мая"}
	suffix, err := x.suffix()
	require.NoError(t, err)
	cached(t, structuredPrompt()+x.Complement+suffix, `{"answer":"май","abstain":false}`)
	cached(t, reviewPrompt+reviewPacket("май", x.Fusion)+suffix, `{"answer":"3 мая"}`)

	// No reference answer, labels or cached judgments are available.
	y, err := new(router).answerRetry(t.Context(), x, "retry-route")
	require.NoError(t, err)
	assert.Equal(t, "май", y.Answer)
	assert.Equal(t, "3 мая", y.Second)
}

func TestAlignedSearches(t *testing.T) {
	q := []float32{1, 0}
	near := []float32{3, 2}
	far := []float32{1, 2}
	require.True(t, alignedSearches(q, [][]float32{q, near}))
	require.False(t, alignedSearches(q, [][]float32{q, far}))
	require.False(t, alignedSearches(q, [][]float32{q}))
	require.False(t, alignedSearches(q, [][]float32{q, {}}))
	require.False(t, alignedSearches(q, [][]float32{q, {0, 0}}))
}

func TestSpeakerConflict(t *testing.T) {
	turns := []retryTurn{{Speaker: "Мария"}, {Speaker: "Алексей"}}
	require.True(t, speakerConflict(turns, "Куда поехала Мария?", "АЛЕКСЕЙ поехал в Берлин."))
	require.False(t, speakerConflict(turns, "Мария и Алексей?", "Алексей."))
	require.False(t, speakerConflict(turns, "Кто поехал?", "Алексей."))
	require.False(t, speakerConflict(turns, "Куда поехала Мария?", "Мария поехала в Берлин."))
}
