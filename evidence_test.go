package memo

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEvidence(t *testing.T) {
	ctx := t.Context()
	b := testBank(t, recordConfig())
	at := time.Unix(100, 0)
	require.NoError(t, b.Record(ctx, "一", []Message{
		{ID: "a", Speaker: "甲", At: at, Text: "何時ですか？"},
		{ID: "b", Speaker: "乙", At: at.Add(time.Second), Text: "午後三時。"},
		{ID: "c", Speaker: "甲", At: at.Add(2 * time.Second), Text: "ありがとう。"},
	}))
	require.NoError(t, b.Record(ctx, "二", []Message{
		{ID: "d", Speaker: "丙", At: at, Text: "明日"},
	}))
	var calls []string
	b.embedder = EmbedBatchFunc(func(_ context.Context, texts []string) ([][]float32, error) {
		calls = append(calls, texts...)
		return [][]float32{{1, 2}}, nil
	})
	t.Run("validation", func(t *testing.T) {
		_, err := b.Context(ctx, "質問", WithBudget(0))
		assert.Error(t, err)
		_, err = b.Context(ctx, "質問", WithBudget(200), WithRewrites(" "))
		assert.Error(t, err)
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		_, err = b.Context(cancelled, "質問", WithBudget(200))
		assert.ErrorIs(t, err, context.Canceled)
		assert.Empty(t, calls)
	})
	t.Run("units", func(t *testing.T) {
		calls = nil
		packet, err := b.Context(ctx, "質問", WithTokens(100, utf8.RuneCountInString))
		require.NoError(t, err)
		assert.Equal(t, []string{queryPrefix + "質問"}, calls)
		assert.LessOrEqual(t, utf8.RuneCountInString(packet), 100)
		assert.Contains(t, packet, "甲: 何時ですか？\n乙: 午後三時。\n甲: ありがとう。")
		assert.NotContains(t, packet, "Complete source")
		packet, err = b.Context(ctx, "質問", WithBudget(1))
		require.NoError(t, err)
		assert.Empty(t, packet)
	})
	t.Run("complete", func(t *testing.T) {
		calls = nil
		packet, err := b.Context(ctx, "質問", WithBudget(8192), WithRewrites("時間"))
		require.NoError(t, err)
		assert.Equal(t, []string{queryPrefix + "質問", queryPrefix + "時間"}, calls)
		assert.Contains(t, packet, "Complete source in this scope (甲):")
		assert.Equal(t, 1, strings.Count(packet, "何時ですか？"))
		assert.Equal(t, 1, strings.Count(packet, "ありがとう。"))
		assert.Equal(t, 1, strings.Count(packet, "明日"))
	})
}

func TestEvidenceNeighbors(t *testing.T) {
	at := time.Unix(100, 0)
	turn := func(pos int, stream, speaker, text string) candidate {
		return candidate{position: pos, stream: stream, message: Message{ID: text, Speaker: speaker, Text: text, At: at.Add(time.Duration(pos) * time.Second)}}
	}
	hits := []candidate{
		turn(1, "a", "B", "reply"),
		turn(4, "b", "X", "unrelated"),
		turn(5, "b", "Y", "different"),
		turn(0, "a", "A", "question"),
		turn(2, "a", "A", "followup"),
	}
	assert.Equal(t, "[1970-01-01]\nA: question\nB: reply\nA: followup\n", evidence(hits, nil, dialogueSpeakers(hits), 46, func(s string) int { return len(s) }))
	assert.Equal(t, "uno dos tres cuatro", joinPassages("uno dos tres", "dos tres cuatro"))
}

func TestDialoguePacking(t *testing.T) {
	ctx := t.Context()
	cfg := recordConfig()
	b := testBank(t, cfg)
	at := time.Unix(0, 0)
	require.NoError(t, b.Record(ctx, "conversation", []Message{
		{ID: "a", Speaker: "س", Text: "مرحبا", At: at},
		{ID: "b", Speaker: "ص", Text: "أهلاً", At: at.Add(time.Second)},
	}))
	require.NoError(t, b.Record(ctx, "solo", []Message{{ID: "c", Speaker: "س", Text: "تذكير", At: at.Add(time.Hour)}}))
	const q = "تذكير"
	hits, err := b.rank(ctx, q)
	require.NoError(t, err)
	expect := packMessages(balance(hits, 8192), terms(q), 8192)
	var calls int
	b.embedder = EmbedBatchFunc(func(_ context.Context, texts []string) ([][]float32, error) {
		calls += len(texts)
		return [][]float32{{1, 2}}, nil
	})
	packet, err := b.Context(ctx, q, WithBudget(8192), WithRewrites("unused"))
	require.NoError(t, err)
	assert.Equal(t, expect, packet)
	assert.Equal(t, 1, calls)
	packet, err = b.Context(ctx, q, WithTokens(30, utf8.RuneCountInString))
	require.NoError(t, err)
	assert.NotEmpty(t, packet)
	assert.LessOrEqual(t, utf8.RuneCountInString(packet), 30)
}

func TestEvidenceIsolation(t *testing.T) {
	ctx := t.Context()
	banks := []*Bank{testBank(t, recordConfig()), testBank(t, recordConfig())}
	text := []string{"秘密", "خاص"}
	for i, b := range banks {
		require.NoError(t, b.Record(ctx, "shared", []Message{{ID: "same", Speaker: "notice", At: time.Unix(1, 0), Text: text[i]}}))
	}
	for i, b := range banks {
		got, err := b.Context(ctx, text[1-i], WithBudget(4096), WithRewrites(text[i]))
		require.NoError(t, err)
		assert.Contains(t, got, text[i])
		assert.NotContains(t, got, text[1-i])
	}
}

func TestEvidenceSources(t *testing.T) {
	at := time.Unix(100, 0)
	size := func(s string) int { return len(s) }
	t.Run("tail", func(t *testing.T) {
		// The final record disqualifies a seemingly small source outside the seed window.
		hits := make([]candidate, 513)
		for i := range hits {
			id := time.Unix(int64(i), 0).Format(time.TimeOnly)
			hits[i] = candidate{stream: id, position: i * 2, message: Message{ID: id, At: at, Speaker: "other", Text: strings.Repeat("x", 180)}}
		}
		hits[0].message.Speaker = "rare"
		hits[0].message.Text = "tiny"
		hits[512].message.Speaker = "rare"
		packet := evidence(hits, nil, dialogueSpeakers(hits), 1024, size)
		assert.NotContains(t, packet, "Complete source")
		assert.Contains(t, packet, "tiny")
		assert.LessOrEqual(t, len(packet), 1024)
	})
	t.Run("rewrite", func(t *testing.T) {
		source := func(id string) candidate {
			return candidate{stream: id, message: Message{ID: id, Speaker: "本", At: at, Text: strings.Repeat(id, 30)}}
		}
		hits := []candidate{source("a"), source("b"), source("c")}
		extra := [][]candidate{{source("c"), source("d")}}
		packet := evidence(hits, extra, dialogueSpeakers(hits), 80, size)
		assert.Contains(t, packet, "[a]")
		assert.Contains(t, packet, "[c]")
		assert.NotContains(t, packet, "[b]")
		assert.NotContains(t, packet, "[d]")
		assert.LessOrEqual(t, len(packet), 80)
	})
}
