package memo

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/kelindar/floats"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChunkMemory(t *testing.T) {
	t.Run("padded Q4", func(t *testing.T) {
		v := make([]float32, 33)
		v[32] = 1
		m, err := buildMemory([][]float32{v})
		require.NoError(t, err)
		require.Len(t, m.chunks, 1+floats.SizeQ4(64))
		score, _, _, err := bestChunk(m.chunks, v)
		require.NoError(t, err)
		assert.InDelta(t, 1, score, 1e-5)
		m.chunks[0] = 4
		_, _, _, err = bestChunk(m.chunks, v)
		assert.Error(t, err)
	})
	t.Run("stronger later pair", func(t *testing.T) {
		assert.Equal(t, []int{1, 3}, boundaries([][]float32{{1, 0}, {.72, .69}, {.4, .92}}))
	})
	t.Run("equal chunk weights", func(t *testing.T) {
		original := [][]float32{{3, 0}, {2, 0}, {0, -1}}
		m, err := buildMemory(original)
		require.NoError(t, err)
		assert.Equal(t, [][]float32{{3, 0}, {2, 0}, {0, -1}}, original)
		assert.InDelta(t, math.Sqrt(.5), m.vector[0], 1e-6)
		assert.InDelta(t, -math.Sqrt(.5), m.vector[1], 1e-6)
		score, lo, hi, err := bestChunk(m.chunks, []float32{0, -1})
		require.NoError(t, err)
		assert.InDelta(t, 1., score, 1e-5)
		assert.Equal(t, 2, lo)
		assert.Equal(t, 3, hi)
	})
	t.Run("malformed chunk", func(t *testing.T) {
		for _, bad := range [][]byte{nil, {1}, {4, 0, 0, 0, 0, 1}, {1, 0, 0, 128, 127, 1}} {
			_, _, _, err := bestChunk(bad, []float32{1})
			assert.Error(t, err)
		}
	})
	t.Run("degenerate parent", func(t *testing.T) {
		_, err := buildMemory([][]float32{{1, 0}, {-1, 0}})
		assert.Error(t, err)
	})
}

func TestStoredChunks(t *testing.T) {
	ctx := t.Context()
	var embedded []string
	cfg := Config{Dims: 1024, Embedder: EmbedBatchFunc(func(_ context.Context, inputs []string) ([][]float32, error) {
		out := make([][]float32, len(inputs))
		for i, s := range inputs {
			embedded = append(embedded, s)
			v := make([]float32, 1024)
			if strings.Contains(s, "piano") {
				v[1] = 1
			} else {
				v[0] = 1
			}
			v[511], v[512] = .1, 100
			out[i] = v
		}
		return out, nil
	})}
	bank := testBank(t, cfg)
	m := Message{ID: "x", At: time.Unix(100, 0).UTC(), Speaker: "Ana", Text: "I run.  I jog. I play piano."}
	require.NoError(t, bank.Record(ctx, "session", []Message{m}))
	assert.Equal(t, []string{"Ana: I run.\n", "Ana: I jog.\n", "Ana: I play piano.\n"}, embedded)
	reopened, err := Open(ctx, bank.store, "episodes", cfg)
	require.NoError(t, err)
	row, err := reopened.rows.Read(ctx, "m:x")
	require.NoError(t, err)
	v, ok := row.Get[[]float32]("embedding")
	require.True(t, ok)
	assert.Len(t, v, 512)
	blob, ok := row.Get[[]byte]("chunks")
	require.True(t, ok)
	assert.Len(t, blob, 2*(1+floats.SizeQ4(512)))
	hits, err := reopened.rank(ctx, "piano")
	require.NoError(t, err)
	require.Len(t, hits, 1)
	assert.Equal(t, m, hits[0].message)
	assert.Equal(t, "I play piano.", hits[0].excerpt())
	assert.Len(t, embedded, 4)
}
