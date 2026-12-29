package episodes

import (
	"context"
	"testing"
	"time"

	"github.com/kelindar/s3"
	"github.com/kelindar/s3/aws"
	"github.com/kelindar/s3/mock"
	"github.com/kelindar/table"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testBank(t *testing.T, cfg Config) *Bank {
	t.Helper()
	server := mock.New("memo-test", "us-east-1")
	t.Cleanup(server.Close)
	key := aws.DeriveKey(server.URL(), "access", "secret", "us-east-1", "s3")
	store, err := table.New("s3://memo-test/test", table.WithBucket(s3.NewBucket(key, "memo-test")), table.WithFlushInterval(time.Millisecond))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, store.Close(context.Background())) })
	b, err := Open(t.Context(), store, "episodes", cfg)
	require.NoError(t, err)
	return b
}

func TestRecall(t *testing.T) {
	ctx := t.Context()
	calls := 0
	cfg := Config{Dims: 2, Generator: GenerateFunc(func(context.Context, string) (string, error) { return "", nil }), Embedder: EmbedBatchFunc(func(context.Context, []string) ([][]float32, error) { calls++; return [][]float32{{1, 0}}, nil })}
	b := testBank(t, cfg)
	for _, id := range []string{"a", "b"} {
		at := time.Now().UTC()
		v := []float32{1, 0}
		if id == "a" {
			v = []float32{0, 1}
		}
		require.NoError(t, b.save(ctx, "s", group{Cue: id, Narrative: id}, []source{{ID: id, At: at}}, v))
	}
	seq := b.Recall(ctx, "query")
	assert.Zero(t, calls)
	var found []string
	for e, err := range seq {
		require.NoError(t, err)
		found = append(found, e.Sources...)
		e.Sources[0] = "changed"
		break
	}
	assert.Equal(t, []string{"b"}, found)
	for e, err := range seq {
		require.NoError(t, err)
		found = append(found, e.Sources...)
	}
	assert.Equal(t, []string{"b", "b", "a"}, found)
	assert.Equal(t, 2, calls)
	cfg.Dims++
	_, err := Open(ctx, b.store, "episodes", cfg)
	assert.ErrorIs(t, err, table.ErrInvalidSchema)
	for _, query := range []string{" ", "bad vector"} {
		b.cfg.Embedder = EmbedBatchFunc(func(context.Context, []string) ([][]float32, error) { return [][]float32{{0, 0}}, nil })
		n := 0
		for e, err := range b.Recall(ctx, query) {
			assert.Error(t, err)
			assert.Empty(t, e)
			n++
		}
		assert.Equal(t, 1, n)
	}
}

func TestEmbeddingProviders(t *testing.T) {
	ctx := t.Context()
	var calls [][]string
	provider := EmbedBatchFunc(func(_ context.Context, texts []string) ([][]float32, error) {
		calls = append(calls, texts)
		out := make([][]float32, len(texts))
		for i, text := range texts {
			out[i] = []float32{1, float32(len(text))}
		}
		return out, nil
	})
	cfg := recordConfig()
	texts := []string{"a", "bb"}
	cfg.Embedder = struct{ table.Embedder }{provider}
	vectors, err := testBank(t, cfg).embed(ctx, texts)
	require.NoError(t, err)
	assert.Equal(t, [][]float32{{1, 1}, {1, 2}}, vectors)
	assert.Equal(t, [][]string{{"a"}, {"bb"}}, calls)
	calls = nil
	cfg.Embedder = provider
	batch, err := testBank(t, cfg).embed(ctx, texts)
	require.NoError(t, err)
	assert.Equal(t, vectors, batch)
	assert.Equal(t, [][]string{texts}, calls)
}

func TestBankSchema(t *testing.T) {
	ctx := t.Context()
	cfg := recordConfig()
	b := testBank(t, cfg)
	schema := b.rows.Schema()
	require.Len(t, schema, 7)
	schema["fragments"] = "JSON"
	schema["model_id"] = "TEXT"
	_, err := b.store.Open(ctx, "legacy", schema)
	require.NoError(t, err)
	_, err = Open(ctx, b.store, "legacy", cfg)
	require.ErrorIs(t, err, table.ErrInvalidSchema)
}
