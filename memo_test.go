package memo

import (
	"context"
	"math"
	"strings"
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
	cfg := recordConfig()
	b := testBank(t, cfg)
	at := time.Now().UTC()
	require.NoError(t, b.Record(ctx, "s", []Message{{ID: "a", Speaker: "Al", At: at, Text: "Pasta"}, {ID: "b", Speaker: "Bea", At: at.Add(time.Minute), Text: "Tacos"}}))
	calls := 0
	b.cfg.Embedder = EmbedBatchFunc(func(context.Context, []string) ([][]float32, error) { calls++; return [][]float32{{1, 2}}, nil })
	seq := b.Recall(ctx, "What did Bea eat?")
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
	require.Len(t, schema, 6)
	assert.Equal(t, "BLOB", schema["chunks"])
	schema["fragments"] = "JSON"
	schema["model_id"] = "TEXT"
	_, err := b.store.Open(ctx, "legacy", schema)
	require.NoError(t, err)
	_, err = Open(ctx, b.store, "legacy", cfg)
	require.ErrorIs(t, err, table.ErrInvalidSchema)
}

func TestLookup(t *testing.T) {
	ctx := t.Context()
	b := testBank(t, recordConfig())
	now := time.Now()
	require.NoError(t, b.Record(ctx, "s", []Message{
		{ID: "a", Speaker: "Lee", Text: "Projet", At: now},
		{ID: "b", Speaker: "Jo", Text: "Unrelated", At: now},
		{ID: "c", Speaker: "Lee", Text: "Офис", At: now},
	}))
	names := map[string][]string{"a": {"Projet", "Île Verte"}, "b": {"Ver", "!"}, "c": {"Москва"}}
	t.Run("explicit names", func(t *testing.T) {
		const q = "ÎLE-VERTE, Москва?"
		var got, want []string
		for ep, err := range b.Recall(ctx, q) {
			require.NoError(t, err)
			if ep.ID != "b" {
				want = append(want, ep.ID)
			}
		}
		for ep, err := range b.Lookup(ctx, q, names) {
			require.NoError(t, err)
			got = append(got, ep.ID)
		}
		require.Len(t, want, 2)
		assert.Equal(t, want, got)
	})
	t.Run("no substring or partial phrase", func(t *testing.T) {
		for _, err := range b.Lookup(ctx, "Île vertebrale", names) {
			require.NoError(t, err)
			t.Fatal("unexpected match")
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		stopped, cancel := context.WithCancel(ctx)
		cancel()
		n := 0
		for _, err := range b.Lookup(stopped, "Москва", names) {
			assert.ErrorIs(t, err, context.Canceled)
			n++
		}
		assert.Equal(t, 1, n)
	})
}

func TestRecallCutoff(t *testing.T) {
	weak := []candidate{{chunkScore: .48, uniqueTerm: true}, {chunkScore: .46}}
	assert.Equal(t, .60, recallCutoff(weak))
	strong := []candidate{{chunkScore: .70}, {chunkScore: .58, uniqueTerm: true}}
	assert.Equal(t, .70, recallCutoff(strong))
	assert.Equal(t, .58, strong[1].chunkScore)
	assert.True(t, math.IsInf(recallCutoff([]candidate{{chunkScore: .2, uniqueTerm: true}}), 1))
}

func TestRecallThreshold(t *testing.T) {
	for _, tc := range []struct {
		name   string
		scores []float64
		want   float64
	}{
		{"weak", []float64{.35, .1}, math.Inf(1)},
		{"below floor", []float64{.53, .3}, math.Inf(1)},
		{"at floor", []float64{.54, .3}, .54},
		{"ties", []float64{.32, .81, .81}, .81},
		{"one", []float64{.78}, .78},
		{"cluster", []float64{.71, .75, .43, .28}, .71},
		{"no clear drop", []float64{.54, .51, .49}, math.Inf(1)},
		{"empty", nil, math.Inf(1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hits := make([]candidate, len(tc.scores))
			for i, s := range tc.scores {
				hits[i].chunkScore = s
			}
			assert.Equal(t, tc.want, recallThreshold(hits))
		})
	}
}

func TestRecallAbstention(t *testing.T) {
	ctx := t.Context()
	cfg := recordConfig()
	cfg.Embedder = EmbedBatchFunc(func(_ context.Context, inputs []string) ([][]float32, error) {
		out := make([][]float32, len(inputs))
		for i, v := range inputs {
			out[i] = []float32{1, 0}
			if strings.Contains(v, "大阪") || strings.Contains(v, "أوساكا") {
				out[i] = []float32{0, 1}
			}
		}
		return out, nil
	})
	b := testBank(t, cfg)
	require.NoError(t, b.Record(ctx, "s", []Message{{ID: "1", Speaker: "نور", Text: "大阪", At: time.Now()}}))
	for query, want := range map[string]int{"أوساكا": 1, "東京": 0} {
		n := 0
		for _, err := range b.Recall(ctx, query) {
			require.NoError(t, err)
			n++
		}
		assert.Equal(t, want, n)
	}
}
