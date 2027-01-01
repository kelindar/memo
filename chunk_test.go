package memo

import (
	"context"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/kelindar/floats"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func BenchmarkChunk(b *testing.B) {
	rng := rand.New(rand.NewPCG(1, 2))
	raw := make([][]float32, 4)
	for i := range raw {
		raw[i] = make([]float32, messageDims)
		for j := range raw[i] {
			raw[i][j] = rng.Float32() - 0.5
		}
	}
	b.Run("cosine", func(b *testing.B) {
		for b.Loop() {
			cosine(raw[0], raw[1])
		}
	})
	b.Run("normalize", func(b *testing.B) {
		v := make([]float32, messageDims)
		for b.Loop() {
			copy(v, raw[0])
			normalize(v)
		}
	})
	b.Run("build", func(b *testing.B) {
		for b.Loop() {
			if _, err := buildMemory(raw); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func TestEmbeddingMath(t *testing.T) {
	for _, n := range []int{3, 511, 512} {
		v := make([]float32, n)
		w := make([]float32, n)
		w[0] = 1
		assert.Zero(t, cosine(v, w))
		assert.False(t, normalize(v))

		v[0], v[n-1] = 3, 4
		assert.InDelta(t, 0.6, cosine(v, w), 1e-6)
		require.True(t, normalize(v))
		assert.InDelta(t, 0.6, v[0], 1e-6)
		assert.InDelta(t, 0.8, v[n-1], 1e-6)

		// Round the reciprocal to float32 before multiplying, as in stored vectors.
		v[0], v[n-1] = 3, 1
		require.True(t, normalize(v))
		assert.Equal(t, 3*float32(1/math.Sqrt(10)), v[0])

		for _, invalid := range []float64{math.Inf(1), math.NaN()} {
			v[0], v[n-1] = 1, float32(invalid)
			assert.False(t, normalize(v))
		}
	}
}

func TestChunkMemory(t *testing.T) {
	t.Run("pool before quantization", func(t *testing.T) {
		// The small component would round to zero in an intermediate int8 vector.
		m, err := buildMemory([][]float32{{1, 0.001}, {1, 0.003}})
		require.NoError(t, err)
		assert.InDelta(t, 0.002, m.vector[1], 1e-7)
	})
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
	cfg := testConfig{Dims: 1024, Embedder: EmbedBatchFunc(func(_ context.Context, inputs []string) ([][]float32, error) {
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
	reopened, err := Open(ctx, "episodes", cfg.Embedder, WithDimensions(cfg.Dims), WithStore(bank.store))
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
