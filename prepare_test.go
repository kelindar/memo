package memo

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPrepare(t *testing.T) {
	ctx := t.Context()
	b := testBank(t, recordConfig())
	require.NoError(t, b.Record(ctx, "s", []Message{{ID: "1", Speaker: "李", Text: "一二三", At: time.Now()}, {ID: "2", Speaker: "أمل", Text: "مرحبا", At: time.Now()}}))
	count := func(s string) int { return len([]rune(s)) }
	for _, limit := range []int{1, 25, 40, 8000} {
		r, err := b.prepare(ctx, "مرحبا", []Option{WithTokens(limit, count)})
		require.NoError(t, err)
		require.LessOrEqual(t, count(r.Text), limit)
		require.LessOrEqual(t, count(r.Focused), limit)
		require.False(t, r.Documents)
	}
	_, err := b.Context(ctx, "مرحبا", WithTokens(0, count))
	require.Error(t, err)
}
