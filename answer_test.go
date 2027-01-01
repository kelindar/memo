package memo

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kelindar/memo/internal/reader"
	"github.com/stretchr/testify/require"
)

func TestAnswerTime(t *testing.T) {
	ctx := t.Context()
	at := time.Date(2026, 1, 2, 0, 15, 0, 0, time.FixedZone("local", 9*3600))
	cfg := recordConfig()
	calls := 0
	cfg.Generator = GenerateFunc(func(_ context.Context, prompt string) (string, error) {
		calls++
		if calls == 1 {
			evidence, _, ok := strings.Cut(strings.TrimPrefix(prompt, reader.Read), "\nQuestion from user")
			require.True(t, ok)
			require.LessOrEqual(t, len(evidence), 130)
			require.Contains(t, evidence, "Анна: Привет")
			require.True(t, strings.HasSuffix(prompt, "\nQuestion from user on 2026-01-02: Где Анна?"))
			return `{"answer":"Иван в Риме","notes":["Иван"]}`, nil
		}
		require.NotContains(t, prompt, "Привет")
		return `{"replacement":"Неизвестно"}`, nil
	})
	b := testBank(t, cfg)
	require.NoError(t, b.Record(ctx, "s", []Message{{ID: "1", Speaker: "Анна", Text: "Привет", At: at}, {ID: "2", Speaker: "Иван", Text: "Я в Риме", At: at}}))
	r, err := b.prepare(ctx, "Где Анна?", []Option{WithBudget(130)})
	require.NoError(t, err)
	require.NotEmpty(t, r.Text)
	require.Zero(t, calls)
	got, err := b.Answer(ctx, "Где Анна?", WithTime(at), WithBudget(16384))
	require.NoError(t, err)
	require.Equal(t, "Неизвестно", got)
	require.Equal(t, 2, calls)
}

func TestAnswerCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cfg := recordConfig()
	cfg.Generator = GenerateFunc(func(context.Context, string) (string, error) {
		cancel()
		return `{"answer":"late"}`, nil
	})
	b := testBank(t, cfg)
	require.NoError(t, b.Record(ctx, "s", []Message{{ID: "m", Speaker: "A", Text: "hello", At: time.Now()}}))
	answer, err := b.Answer(ctx, "hello?")
	require.ErrorIs(t, err, context.Canceled)
	require.Empty(t, answer)
}
