package bench

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/kelindar/memo"
	"github.com/kelindar/memo/internal/reader"
	"github.com/stretchr/testify/require"
)

func TestDatedConversation(t *testing.T) {
	m := testModels(t, 0)
	c := Case{ID: "q", Date: "2026-02-02", Question: "Where is Ana?", Reference: "Paris"}
	h := History{Cases: []Case{c}, Messages: [][]memo.Message{{{ID: "a", At: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), Speaker: "Ana", Text: "I moved from Lyon to Paris."}}}}
	require.True(t, h.datedConversation())
	for _, other := range []Case{{}, {Date: c.Date, Instructions: "custom"}, {Date: c.Date, Rubric: []string{"rule"}}, {Date: c.Date, Prefix: "context"}} {
		require.False(t, History{Cases: []Case{other}}.datedConversation())
	}
	const packet = "[2026-02-01]\nAna: I moved from Lyon to Paris.\n"
	const draft = `{"answer":"Lyon","notes":["Lyon","Paris"],"abstain":false}`
	for prompt, reply := range map[string]string{
		c.readerPrompt(packet):                `{"answer":"","abstain":true}`,
		c.readerPrompt(packet) + answerFormat: draft,
		reader.Update + draft + "\nQuestion from user on 2026-02-02: Where is Ana?": `{"kind":"update","old":"Lyon","new":"Paris","correction":"Paris"}`,
		longJudgePrompt(c, "Paris"): `{"correct":true}`,
	} {
		_, err := m.db.Exec("INSERT INTO responses VALUES(?,?)", responseKey(prompt), []byte(reply))
		require.NoError(t, err)
	}
	rows, err := m.dated(t.Context(), "longmemeval", h, 4096, func(_ context.Context, texts []string) ([][]float32, error) {
		out := make([][]float32, len(texts))
		for i := range out {
			out[i] = make([]float32, 512)
			out[i][0] = 1
		}
		return out, nil
	})
	require.NoError(t, err)
	require.Equal(t, []Result{{ID: c.ID, Question: c.Question, Answer: "Paris", Score: 1, Packet: packet}}, rows)
}

func TestBudget(t *testing.T) {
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
