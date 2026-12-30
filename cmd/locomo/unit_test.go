package main

import (
	"context"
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

func TestExchanges(t *testing.T) {
	at := time.Unix(100, 0)
	turns := []passage{
		{msg: memo.Message{At: at, Speaker: "Ana", Text: "What do you play?"}},
		{msg: memo.Message{At: at.Add(1), Speaker: "Ben", Text: "Violin. You?"}},
		{msg: memo.Message{At: at.Add(2), Speaker: "Ana", Text: "Guitar. Can we practice?"}},
		{msg: memo.Message{At: at.Add(3), Speaker: "Ana", Text: "Today?"}},
		{msg: memo.Message{At: at.Add(time.Hour), Speaker: "Ben", Text: "Yes."}},
	}
	groups := exchanges(turns)
	require.Len(t, groups, 4)
	assert.Equal(t, "Ana: What do you play?\nBen: Violin. You?", unitText(groups[0], nil))
	selected := map[time.Time][]string{at.Add(1): {"Violin."}}
	assert.Equal(t, "Ben: Violin.", unitText(groups[0], selected))
	assert.Empty(t, unitText(groups[1], selected))
	assert.Len(t, groups[3], 1)

	t.Run("model boundaries", func(t *testing.T) {
		turns[1].msg.Text = "Violin."
		groups := pairTurns(turns, []bool{false, false, true, true, true})
		require.Len(t, groups, 4)
		assert.Equal(t, "Ana: What do you play?", unitText(groups[0], nil))
		assert.Equal(t, "Ben: Violin.\nAna: Guitar. Can we practice?", unitText(groups[1], nil))
		assert.Len(t, groups[2], 1)
		assert.Len(t, groups[3], 1)
	})
}

func TestLexicalUnit(t *testing.T) {
	ctx := t.Context()
	server := mock.New("trial", "us-east-1")
	t.Cleanup(server.Close)
	key := aws.DeriveKey(server.URL(), "access", "secret", "us-east-1", "s3")
	store, err := table.New("s3://trial/test", table.WithBucket(s3.NewBucket(key, "trial")), table.WithFlushInterval(time.Millisecond))
	require.NoError(t, err)
	defer store.Close(context.Background())
	at := time.Unix(10, 0).UTC()
	later := at.Add(1)
	query := make([]float32, 1024)
	query[0] = 1
	rows, err := writeSized(ctx, store, "sample", []memoryEpisode{{at: at}, {at: later}}, []string{"A: Hello.", "B: Violin."}, [][]float32{query, nil}, 1024)
	require.NoError(t, err)
	index := unitIndex{rows: rows, width: 1024, lexical: []time.Time{later}, groups: map[time.Time][]memo.Message{
		at: {{Speaker: "A", Text: "Hello.", At: at}}, later: {{Speaker: "B", Text: "Violin.", At: later}},
	}}
	evidence, err := index.evidence(ctx, query, terms("Who plays violin?"), "raw-next-unit-select")
	require.NoError(t, err)
	assert.Equal(t, "[1970-01-01]\nA: Hello.\nB: Violin.\n", evidence)

	t.Run("message retrieval", func(t *testing.T) {
		first, next := make([]float32, 512), make([]float32, 512)
		first[0], next[1] = 1, 1
		tableRows, err := writeSized(ctx, store, "messages", []memoryEpisode{{at: at}, {at: later}}, []string{"A: Hello.", "B: Violin."}, [][]float32{first, next}, 512)
		require.NoError(t, err)
		messages := unitIndex{rows: tableRows, width: 512}
		for _, variant := range []string{"raw-next-unit-message", "raw-next-unit-late"} {
			assert.Equal(t, variant == "raw-next-unit-late", pooled(variant))
			got, err := messages.evidence(ctx, query, terms("Who plays violin?"), variant)
			require.NoError(t, err)
			assert.Equal(t, evidence, got)
		}
	})
}
