package episodes

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kelindar/table"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestContextRecall(t *testing.T) {
	ctx := t.Context()
	cfg := recordConfig()
	embed := cfg.Embedder.(batchEmbedder)
	var queries []int
	cfg.Embedder = EmbedBatchFunc(func(ctx context.Context, texts []string) ([][]float32, error) {
		queries = append(queries, len(texts))
		return embed.EmbedBatch(ctx, texts)
	})
	const question = "Where did Jo go?"
	const record = "[2026-01-01]\nJo: I went to Zürich.\n"
	var generations int
	cfg.Generator = GenerateFunc(func(_ context.Context, prompt string) (string, error) {
		generations++
		switch {
		case strings.HasPrefix(prompt, partitionPrompt):
			return oneGroup, nil
		case strings.HasPrefix(prompt, "Compress this dated dialogue"):
			assert.NotContains(t, prompt, question)
			return `{"1":"Trip to Zürich."}`, nil
		case strings.HasPrefix(prompt, "Answer from the dated conversation"):
			assert.Contains(t, prompt, record)
			assert.Contains(t, prompt, question)
			return `{"notes":["trip"],"answer":"Zürich"}`, nil
		default:
			return "", errors.New("unexpected generation")
		}
	})
	b := testBank(t, cfg)
	page := []Message{{ID: "thread/42", Speaker: "Jo", At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Text: "I went to Zürich."}}
	require.NoError(t, b.Record(ctx, "chat", page))
	queries = nil
	reopened, err := Open(ctx, b.store, "episodes", cfg)
	require.NoError(t, err)
	require.NoError(t, reopened.Record(ctx, "chat", page))
	assert.Empty(t, queries)
	assert.Equal(t, 2, generations)

	got, err := reopened.Context(ctx, question, len(record))
	require.NoError(t, err)
	assert.Equal(t, record, got)
	assert.Equal(t, []int{1}, queries)
	got, err = reopened.Context(ctx, question, len(record)-1)
	require.NoError(t, err)
	assert.Empty(t, got)
	got, err = reopened.Answer(ctx, question, 0)
	require.NoError(t, err)
	assert.Equal(t, "Zürich", got)
	assert.Equal(t, 3, generations)
	assert.Equal(t, []int{1, 1, 1}, queries)
}

func TestContextFacts(t *testing.T) {
	ctx := t.Context()
	cfg := recordConfig()
	cfg.Generator = GenerateFunc(func(_ context.Context, prompt string) (string, error) {
		if strings.HasPrefix(prompt, partitionPrompt) {
			return `{"groups":[{"indices":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18],"cue":"travel","narrative":"trips"}],"ignored":[]}`, nil
		}
		return `{"17":"Paris","18":"Rome"}`, nil
	})
	b := testBank(t, cfg)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	// Equal vectors and a shared episode leave message ID as the tie-breaker.
	var page []Message
	for i := 1; i <= 18; i++ {
		page = append(page, Message{ID: fmt.Sprintf("m%02d", i), At: at.Add(time.Duration(i) * time.Minute), Speaker: "Jo", Text: "original"})
	}
	page[16].Speaker = "John"
	require.NoError(t, b.Record(ctx, "chat", page))
	reopened, err := Open(ctx, b.store, "episodes", cfg)
	require.NoError(t, err)
	got, err := reopened.Context(ctx, "Where did Jo go?", 0)
	require.NoError(t, err)
	assert.Equal(t, "[2026-01-01]\n"+strings.Repeat("Jo: original\n", 16)+"Jo: Rome\n", got)
	got, err = reopened.Context(ctx, "Where did they go?", 0)
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(got, "John: Paris\nJo: Rome\n"))
}

func TestContextRetry(t *testing.T) {
	ctx := t.Context()
	page := []Message{{ID: "m", At: time.Unix(100, 0), Speaker: "A", Text: "report"}}
	t.Run("interrupted fact extraction", func(t *testing.T) {
		cfg := recordConfig()
		var partitions, facts int
		failed := errors.New("offline")
		cfg.Generator = GenerateFunc(func(_ context.Context, prompt string) (string, error) {
			if strings.HasPrefix(prompt, partitionPrompt) {
				partitions++
				return oneGroup, nil
			}
			facts++
			if facts == 1 {
				return "", failed
			}
			return `{"1":"report"}`, nil
		})
		b := testBank(t, cfg)
		require.ErrorIs(t, b.Record(ctx, "chat", page), failed)
		reopened, err := Open(ctx, b.store, "episodes", cfg)
		require.NoError(t, err)
		require.NoError(t, reopened.Record(ctx, "chat", page))
		assert.Equal(t, 1, partitions)
		assert.Equal(t, 2, facts)
		got, err := reopened.Context(ctx, "report", 0)
		require.NoError(t, err)
		assert.Equal(t, "[1970-01-01]\nA: report\n", got)
		count, err := reopened.rows.Count(ctx)
		require.NoError(t, err)
		assert.EqualValues(t, 2, count)
		_, err = b.store.Open(ctx, "episodes_messages", nil)
		assert.True(t, table.IsNotFound(err))
		var ids []string
		for ep, err := range reopened.Recall(ctx, "report") {
			require.NoError(t, err)
			ids = append(ids, ep.Sources...)
		}
		assert.Equal(t, []string{"m"}, ids)
	})
	t.Run("ignored turn", func(t *testing.T) {
		cfg := recordConfig()
		calls := 0
		cfg.Generator = GenerateFunc(func(_ context.Context, prompt string) (string, error) {
			calls++
			if strings.HasPrefix(prompt, partitionPrompt) {
				return `{"groups":[],"ignored":[1]}`, nil
			}
			return "{}", nil
		})
		b := testBank(t, cfg)
		require.NoError(t, b.Record(ctx, "chat", page))
		before := calls
		require.NoError(t, b.Record(ctx, "chat", page))
		assert.Error(t, b.Record(ctx, "another", page))
		assert.Equal(t, before, calls)
		got, err := b.Context(ctx, "report", 0)
		require.NoError(t, err)
		assert.Contains(t, got, "A: report")
	})
}

func TestContextValidation(t *testing.T) {
	ctx := t.Context()
	cfg := recordConfig()
	cfg.Embedder = EmbedBatchFunc(func(context.Context, []string) ([][]float32, error) {
		t.Fatal("invalid query invoked the embedder")
		return nil, nil
	})
	cfg.Generator = GenerateFunc(func(context.Context, string) (string, error) {
		t.Fatal("invalid query invoked the reader")
		return "", nil
	})
	b := testBank(t, cfg)
	_, err := b.Context(ctx, "question", -1)
	assert.Error(t, err)
	_, err = b.Answer(ctx, " ", 0)
	assert.Error(t, err)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = b.Context(canceled, "question", 0)
	assert.ErrorIs(t, err, context.Canceled)
}
