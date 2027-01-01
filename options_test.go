package memo

import (
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOptions(t *testing.T) {
	ctx := t.Context()
	cfg := recordConfig()
	store := testBank(t, cfg).store
	b, err := Open(ctx, "other", cfg.Embedder, WithDimensions(cfg.Dims), WithStore(store), WithBudget(1))
	require.NoError(t, err)
	require.NoError(t, b.Record(ctx, "s", []Message{{ID: "1", Speaker: "Jo", Text: "東京", At: time.Now()}}))
	text, err := b.Context(ctx, "where", WithTokens(12, utf8.RuneCountInString))
	require.NoError(t, err)
	assert.Contains(t, text, "東京")
	assert.LessOrEqual(t, utf8.RuneCountInString(text), 12)
	text, err = b.Context(ctx, "where")
	require.NoError(t, err)
	assert.Empty(t, text)
	require.NoError(t, b.Close(ctx))
	assert.NoError(t, store.Flush(ctx))
	for _, opt := range []Option{nil, WithDimensions(0), WithBudget(0), WithTokens(10, nil), WithGenerator(nil), WithStore(nil), WithTime(time.Now()), WithRewrites("other")} {
		_, err := Open(ctx, "bad", cfg.Embedder, WithDimensions(cfg.Dims), WithStore(store), opt)
		assert.Error(t, err)
	}
}
