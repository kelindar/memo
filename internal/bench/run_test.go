package bench

import (
	"math"
	"testing"

	"github.com/kelindar/memo"
	"github.com/kelindar/memo/internal/reader"
	"github.com/stretchr/testify/require"
)

func TestDatedConversation(t *testing.T) {
	m := testModels(t, 0)
	c := Case{ID: "q", Date: "2026-02-02", Question: "Where is Ana?", Reference: "Paris"}
	const packet = "[2026-02-01]\nAna: I moved from Lyon to Paris.\n"
	prompt := packet + "\n" + reader.Reason + reader.Guidance + "\nQuestion from user on " + c.Date + ": " + c.Question
	for prompt, reply := range map[string]string{prompt: `{"answer":"Paris"}`, longJudgePrompt(c, "Paris"): `{"correct":true}`} {
		_, err := m.db.Exec("INSERT INTO responses VALUES(?,?)", responseKey(prompt), []byte(reply))
		require.NoError(t, err)
	}
	row, err := m.answer(t.Context(), "longmemeval", c, memo.Reading{Text: packet}, "")
	require.NoError(t, err)
	require.Equal(t, Result{ID: c.ID, Question: c.Question, Answer: "Paris", Score: 1, Packet: packet}, row)
}

func TestBudget(t *testing.T) {
	for _, limit := range []int{-1, 8001} {
		_, err := Run(t.Context(), nil, Options{EvidenceTokens: limit})
		require.ErrorContains(t, err, "token budget")
	}
	require.ErrorContains(t, Report{EvidenceTokens: 8000}.Freeze(), "default evidence")
	for _, limit := range []int{-1, 49153} {
		_, err := Run(t.Context(), nil, Options{EvidenceBytes: limit})
		require.ErrorContains(t, err, "evidence")
	}
	require.ErrorContains(t, Report{EvidenceBytes: 4096}.Freeze(), "default evidence")
	for _, budget := range []float64{-0.01, 0.1, math.NaN()} {
		_, err := Run(t.Context(), nil, Options{Budget: budget})
		require.ErrorContains(t, err, "budget")
	}
}
