package memo

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func recordConfig() testConfig {
	return testConfig{Dims: 2,

		Embedder: EmbedBatchFunc(func(_ context.Context, texts []string) ([][]float32, error) {
			vectors := make([][]float32, len(texts))
			for i := range vectors {
				vectors[i] = []float32{1, 2}
			}
			return vectors, nil
		}),
	}
}

func TestRecord(t *testing.T) {
	ctx := t.Context()
	first := Message{ID: "a", At: time.Unix(100, 0), Speaker: "A", Text: "report"}
	second := Message{ID: "b", At: time.Unix(90, 0), Speaker: "B", Text: "pdf"}

	first.ID = "a/b"
	cfg := recordConfig()
	var inputs []string
	embed := cfg.Embedder.(EmbedBatchFunc)
	cfg.Embedder = EmbedBatchFunc(func(ctx context.Context, texts []string) ([][]float32, error) {
		inputs = append(inputs, texts...)
		return embed(ctx, texts)
	})
	b := testBank(t, cfg)
	require.NoError(t, b.Record(ctx, "s", []Message{first, first}))
	require.NoError(t, b.Record(ctx, "s", []Message{first, second}))
	reopened, err := Open(ctx, "episodes", cfg.Embedder, WithDimensions(cfg.Dims), WithStore(b.store))
	require.NoError(t, err)
	require.NoError(t, reopened.Record(ctx, "s", []Message{first, second}))
	assert.Equal(t, []string{"A: report\n", "B: pdf\n"}, inputs)
	assert.Error(t, b.Record(ctx, "other", []Message{first}))
	changed := first
	changed.Text = "modified"
	assert.Error(t, b.Record(ctx, "s", []Message{changed}))
	assert.Error(t, b.Record(ctx, "s", []Message{{}}))
	assert.Error(t, b.Record(ctx, " ", []Message{first}))
	var count int
	for _, err := range b.rows.Each(ctx) {
		require.NoError(t, err)
		count++
	}
	assert.Equal(t, 2, count)
}

func TestRecordRetry(t *testing.T) {
	cfg := recordConfig()
	cfg.Embedder = EmbedBatchFunc(func(context.Context, []string) ([][]float32, error) { return nil, context.Canceled })
	b := testBank(t, cfg)
	page := []Message{{ID: "1", At: time.Now(), Speaker: "Jo", Text: "hi"}}
	assert.ErrorIs(t, b.Record(t.Context(), "s", page), context.Canceled)
	b.embedder = recordConfig().Embedder
	assert.NoError(t, b.Record(t.Context(), "s", page))
}
