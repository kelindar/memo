package episodes

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const oneGroup = `{"groups":[{"indices":[1],"cue":"report","narrative":"request"}],"ignored":[]}`

func partitioner(generate GenerateFunc) Generator {
	return GenerateFunc(func(ctx context.Context, prompt string) (string, error) {
		if strings.HasPrefix(prompt, factPrompt) {
			return "{}", nil
		}
		return generate(ctx, prompt)
	})
}

func recordConfig() Config {
	return Config{Dims: 2,
		Generator: partitioner(func(context.Context, string) (string, error) { return oneGroup, nil }),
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
	t.Run("immutable messages", func(t *testing.T) {
		cfg := recordConfig()
		calls := 0
		cfg.Generator = partitioner(func(_ context.Context, prompt string) (string, error) {
			calls++
			assert.True(t, strings.HasPrefix(prompt, "Partition"))
			return oneGroup, nil
		})
		b := testBank(t, cfg)
		for _, m := range []Message{first, second, first} {
			require.NoError(t, b.Record(ctx, "x", []Message{m}))
		}
		assert.Equal(t, 2, calls)
		for range 2 {
			got := map[string]Message{}
			for e, err := range b.Recall(ctx, "report") {
				require.NoError(t, err)
				require.Len(t, e.Messages, 1)
				got[e.Sources[0]] = e.Messages[0]
				e.Messages[0].Text = "mutated"
			}
			require.Len(t, got, 2)
			assert.Equal(t, first.Text, got[first.ID].Text)
			assert.Equal(t, second.Speaker, got[second.ID].Speaker)
			assert.True(t, second.At.Equal(got[second.ID].At))
		}
	})
	t.Run("replay", func(t *testing.T) {
		cfg := recordConfig()
		calls := 0
		cfg.Generator = partitioner(func(context.Context, string) (string, error) { calls++; return oneGroup, nil })
		b := testBank(t, cfg)
		require.NoError(t, b.Record(ctx, "x", []Message{first, first}))
		require.NoError(t, b.Record(ctx, "x", []Message{first}))
		assert.Error(t, b.Record(ctx, "y", []Message{first}))
		changed := first
		changed.Text = "changed"
		assert.Error(t, b.Record(ctx, "x", []Message{changed}))
		assert.Error(t, b.Record(ctx, "x", []Message{first, changed}))
		assert.Equal(t, 1, calls)
	})
	t.Run("invalid partition", func(t *testing.T) {
		cfg := recordConfig()
		calls := 0
		cfg.Generator = partitioner(func(context.Context, string) (string, error) { calls++; return oneGroup, nil })
		b := testBank(t, cfg)
		assert.Error(t, b.Record(ctx, "x", []Message{first, second}))
		assert.Equal(t, 2, calls)
		n, err := b.rows.Count(ctx)
		require.NoError(t, err)
		assert.Zero(t, n)
	})
	t.Run("chronological sources", func(t *testing.T) {
		cfg := recordConfig()
		cfg.Generator = partitioner(func(context.Context, string) (string, error) {
			return strings.Replace(oneGroup, "[1]", "[1,2]", 1), nil
		})
		b := testBank(t, cfg)
		require.NoError(t, b.Record(ctx, "x", []Message{first, second}))
		var episodes []Episode
		for ep, err := range b.Recall(ctx, "report") {
			require.NoError(t, err)
			episodes = append(episodes, ep)
		}
		require.Len(t, episodes, 1)
		assert.Equal(t, []string{"b", "a"}, episodes[0].Sources)
		assert.True(t, episodes[0].Start.Equal(second.At))
		assert.True(t, episodes[0].End.Equal(first.At))
	})
}
