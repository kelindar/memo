package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kelindar/memo"
	"github.com/kelindar/s3"
	"github.com/kelindar/s3/aws"
	"github.com/kelindar/s3/mock"
	"github.com/kelindar/table"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConsolidate(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx := t.Context()
	server := mock.New("test", "us-east-1")
	t.Cleanup(server.Close)
	key := aws.DeriveKey(server.URL(), "access", "secret", "us-east-1", "s3")
	store, err := table.New("s3://test/unit", table.WithBucket(s3.NewBucket(key, "test")), table.WithFlushInterval(time.Millisecond))
	require.NoError(t, err)
	defer store.Close(context.Background())
	rows, err := store.Open(ctx, "original", table.Schema{"narrative": "TEXT", "sources": "JSON"})
	require.NoError(t, err)
	for i, fact := range []string{"later", "earlier"} {
		_, receipt := rows.Write(ctx, "m:"+fact, func(row *table.Row) error {
			if err := row.Set("narrative", fact); err != nil {
				return err
			}
			return row.Set("sources", []memo.Message{{Speaker: "Jo", ID: fact, Text: "private raw source", At: time.Unix(int64(2-i), 0)}})
		})
		require.NoError(t, receipt.Wait())
	}
	cached(t, rewritePrompt+"\nNew facts:\n[1970-01-01] Jo: earlier\n", `{"memory":"old"}`)
	cached(t, rewritePrompt+"old\nNew facts:\n[1970-01-01] Jo: later\n", `{"memory":"updated"}`)
	var inputs []string
	v := make([]float32, dims)
	v[0] = 1
	summary, count, err := new(router).consolidate(ctx, rows, store, "summary", func(_ context.Context, texts []string) ([][]float32, error) {
		inputs = append(inputs, texts...)
		return [][]float32{v}, nil
	})
	require.NoError(t, err)
	assert.Equal(t, 2, count)
	assert.Equal(t, []string{"updated"}, inputs)
	text, err := summaryEvidence(ctx, summary, v)
	require.NoError(t, err)
	assert.Equal(t, "updated", text)
	n := 0
	for row, err := range summary.Each(ctx) {
		require.NoError(t, err)
		n++
		assert.Equal(t, "memory", row.ID())
	}
	assert.Equal(t, 1, n)
}

func TestRewriteLimit(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx := t.Context()
	full := strings.Repeat("a", 8192)
	cached(t, "exact", `{"memory":"`+full+`"}`)
	cached(t, "long", `{"memory":"`+full+`b"}`)
	cached(t, condensePrompt+full+"b", `{"memory":"first and last"}`)
	r := new(router)
	text, err := r.rewrite(ctx, "exact")
	require.NoError(t, err)
	assert.Equal(t, full, text)
	text, err = r.rewrite(ctx, "long")
	require.NoError(t, err)
	assert.Equal(t, "first and last", text)
	cached(t, condensePrompt+full+"b", `{"memory":"`+full+`c"}`)
	_, err = r.rewrite(ctx, "long")
	assert.ErrorContains(t, err, "8 KiB")
}
