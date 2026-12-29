package main

import (
	"context"
	"encoding/json"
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

func TestEpisodeMemory(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx := t.Context()
	server := mock.New("trial", "us-east-1")
	t.Cleanup(server.Close)
	key := aws.DeriveKey(server.URL(), "access", "secret", "us-east-1", "s3")
	store, err := table.New("s3://trial/test", table.WithBucket(s3.NewBucket(key, "trial")), table.WithFlushInterval(time.Millisecond))
	require.NoError(t, err)
	defer store.Close(context.Background())
	rows, err := store.Open(ctx, "original", table.Schema{"sources": "JSON", "cue": "TEXT", "narrative": "TEXT"})
	require.NoError(t, err)
	write := func(id, cue, text string, m memo.Message) {
		t.Helper()
		_, receipt := rows.Write(ctx, id, func(row *table.Row) error {
			if err := row.Set("cue", cue); err != nil {
				return err
			}
			if err := row.Set("narrative", text); err != nil {
				return err
			}
			return row.Set("sources", []memo.Message{m})
		})
		require.NoError(t, receipt.Wait())
	}
	first := memo.Message{ID: "a", Speaker: "Jo", Text: "raw original", At: time.Unix(0, 0)}
	second := memo.Message{ID: "b", Speaker: "Bo", Text: "raw reply", At: time.Unix(86400, 0)}
	write("later", "Travel", "Bo left", second)
	write("earlier", "Books", "unused", first)
	write("m:a", "", "read Dune", first)
	cached(t, episodeMemoryPrompt+"1. [1970-01-01] Books\nJo: read Dune\n2. [1970-01-02] Travel\nBo left\n", `{"2":"Bo departed.","1":"Jo read Dune."}`)
	a, b := make([]float32, dims), make([]float32, dims)
	a[0], b[1] = 1, 1
	compact, total, kept, err := new(router).episodeMemories(ctx, rows, store, "compact", func(_ context.Context, texts []string) ([][]float32, error) {
		assert.Equal(t, []string{"Jo read Dune.", "Bo departed."}, texts)
		return [][]float32{a, b}, nil
	})
	require.NoError(t, err)
	assert.Equal(t, 3, total)
	assert.Equal(t, 2, kept)
	evidence, err := episodeMemoryEvidence(ctx, compact, b)
	require.NoError(t, err)
	assert.Equal(t, "[1970-01-01] Jo read Dune.\n[1970-01-02] Bo departed.\n", evidence)
	write("m:b", "", "", second)
	facts, total, kept, err := factMemories(ctx, rows, store, "facts", func(_ context.Context, texts []string) ([][]float32, error) {
		assert.Equal(t, []string{"Jo: read Dune"}, texts)
		return [][]float32{a}, nil
	})
	require.NoError(t, err)
	assert.Equal(t, 4, total)
	assert.Equal(t, 1, kept)
	got, err := new(router).messageEvidence(ctx, facts, a, "fact-only", "")
	require.NoError(t, err)
	assert.Equal(t, "[1970-01-01]\nJo: read Dune\n", got)
	s := sample{Conversation: map[string]json.RawMessage{
		"session_1":           json.RawMessage(`[{"dia_id":"a","speaker":"Jo","text":"original: Dune"},{"dia_id":"b","speaker":"Bo","text":"Thanks!"}]`),
		"session_1_date_time": json.RawMessage(`"1:00 pm on 1 January, 1970"`),
	}}
	raw, n, err := rawMemories(ctx, s, store, "raw", func(_ context.Context, texts []string) ([][]float32, error) {
		if len(texts) == 0 {
			return nil, nil
		}
		assert.Equal(t, []string{"Jo: original: Dune", "Bo: Thanks!"}, texts)
		return [][]float32{a, b}, nil
	}, "raw-only")
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	got, err = new(router).messageEvidence(ctx, raw, b, "raw-only", "")
	require.NoError(t, err)
	assert.Equal(t, "[1970-01-01]\nJo: original: Dune\nBo: Thanks!\n", got)
	full := strings.Repeat("x", 8192-14)
	_, receipt := compact.Write(ctx, "e:000001", func(row *table.Row) error { return row.Set("narrative", full) })
	require.NoError(t, receipt.Wait())
	evidence, err = episodeMemoryEvidence(ctx, compact, b)
	require.NoError(t, err)
	assert.Equal(t, "[1970-01-02] "+full+"\n", evidence)
}
