package bench

import (
	"context"
	"testing"
	"time"

	"github.com/kelindar/memo"
	"github.com/kelindar/memo/internal/reader"
	"github.com/stretchr/testify/require"
)

func TestReaderPrompt(t *testing.T) {
	c := Case{Question: "Quand ?", Date: "2026-01-03"}
	const packet = "[2026-01-01]\nAna: Demain.\n"
	const question = "\nQuestion from user on 2026-01-03: Quand ?"
	require.Equal(t, reader.Read+packet+question, c.readerPrompt(packet))
	c.Instructions = "Réponds en français."
	require.Equal(t, packet+"\n"+c.Instructions+question, c.readerPrompt(packet))
}

func TestBank(t *testing.T) {
	ctx := t.Context()
	bank, closeBank, err := newBank(ctx, func(_ context.Context, texts []string) ([][]float32, error) {
		vs := make([][]float32, len(texts))
		for i := range texts {
			vs[i] = make([]float32, 512)
			vs[i][0] = 1
		}
		return vs, nil
	})
	require.NoError(t, err)
	defer closeBank()
	require.NoError(t, bank.Record(ctx, "0", []memo.Message{{ID: "1", At: time.Unix(1, 0), Speaker: "Ana", Text: "I moved to Porto."}}))
	text, err := bank.Evidence(ctx, "Porto", 8192, nil)
	require.NoError(t, err)
	require.Contains(t, text, "I moved to Porto.")
}
