package memo

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSpeakerCompression(t *testing.T) {
	hits := make([]candidate, 25)
	for i := range hits {
		speaker := "Jo"
		if i < 9 {
			speaker = "Bo"
		}
		hits[i].lo, hits[i].hi = 1, 2
		hits[i].message = Message{At: time.Unix(int64(i), 0), Speaker: speaker, Text: fmt.Sprintf("Detail%d. I like pasta.", i+1)}
	}
	for _, tc := range []struct {
		question string
		full     func(int) bool
	}{
		{"Does JO like pasta?", func(rank int) bool { return rank != 9 && rank <= 24 }},
		{"Do Jo and Bo like pasta?", func(rank int) bool { return rank <= 24 }},
		{"Who likes pasta?", func(rank int) bool { return rank <= 16 }},
	} {
		t.Run(tc.question, func(t *testing.T) {
			got := packMessages(hits, terms(tc.question), 8192)
			for rank := 1; rank <= len(hits); rank++ {
				detail := fmt.Sprintf("Detail%d.", rank)
				assert.Equal(t, tc.full(rank), strings.Contains(got, detail), "rank %d", rank)
			}
			assert.Equal(t, len(hits), strings.Count(got, "I like pasta."))
		})
	}
}

func TestLongMessageCompression(t *testing.T) {
	for _, budget := range []int{4096, 8192} {
		t.Run(fmt.Sprint(budget), func(t *testing.T) {
			// Equal byte lengths must behave alike even with multibyte text.
			exact := strings.Repeat("é", budget/32-4) + ". Detail"
			long := "x" + exact
			require.Len(t, exact, budget/16)
			var hits []candidate
			for i, text := range []string{long, long, long, long, exact} {
				hits = append(hits, candidate{
					message: Message{At: time.Unix(int64(i), 0).UTC(), Speaker: "Jo", Text: text},
					lo:      1, hi: 2,
				})
			}
			want := "[1970-01-01]\n" + strings.Repeat("Jo: "+long+"\n", 3) + "Jo: Detail\nJo: " + exact + "\n"
			for _, query := range []string{"Jo", "Who"} {
				assert.Equal(t, want, packMessages(hits, terms(query), budget))
			}
			assert.Equal(t, long, hits[3].message.Text)
		})
	}
}

func TestContext(t *testing.T) {
	ctx := t.Context()
	cfg := recordConfig()
	calls := 0
	cfg.Generator = GenerateFunc(func(_ context.Context, prompt string) (string, error) {
		calls++
		assert.Contains(t, prompt, "Jo: café")
		return `{"answer":"café"}`, nil
	})
	b := testBank(t, cfg)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, b.Record(ctx, "s", []Message{{ID: "1", Speaker: "Jo", Text: "café", At: at}}))
	const full = "Complete source in this scope (Jo):\n[2026-01-01]\nJo: café\n"
	const short = "Jo [s]: café\n"
	for limit, want := range map[int]string{8192: full, len(short): short, len(short) - 1: ""} {
		got, err := b.Context(ctx, "where", WithBudget(limit))
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
	assert.Zero(t, calls)
	got, err := b.Answer(ctx, "where")
	require.NoError(t, err)
	assert.Equal(t, "café", got)
	assert.Equal(t, 1, calls)
	b.defaults.Generate = nil
	_, err = b.Answer(ctx, "where")
	assert.ErrorContains(t, err, "generator")
	_, err = b.Context(ctx, " ")
	assert.Error(t, err)
	_, err = b.Context(ctx, "where", WithBudget(-1))
	assert.Error(t, err)
}

func TestStreamNeighbors(t *testing.T) {
	at := time.Now()
	hits := []candidate{
		{stream: "a", message: Message{At: at, Speaker: "Jo"}},
		{stream: "b", message: Message{At: at.Add(time.Second), Speaker: "Li"}},
		{stream: "a", message: Message{At: at.Add(time.Minute), Speaker: "Bo"}},
	}
	rankDialogue(hits, terms("Jo"))
	promoteTurns(hits, 1)
	assert.Equal(t, "Jo", hits[0].message.Speaker)
	assert.Equal(t, "Bo", hits[1].message.Speaker)
	assert.Equal(t, "Li", hits[2].message.Speaker)
}
func TestRouteDialogue(t *testing.T) {
	for _, question := range []string{"when did Jo arrive", "how many visits", "Jo", "乔"} {
		hits := []candidate{
			{message: Message{Speaker: "Jo"}, stream: "a"},
			{message: Message{Speaker: "Jo"}, stream: "a"},
			{message: Message{Speaker: "Li", Text: "last week"}, stream: "b"},
			{message: Message{Speaker: "Li", Text: "yesterday"}, stream: "c"},
		}
		routeDialogue(hits, terms(question))
		assert.Equal(t, "Jo", hits[1].message.Speaker, question)
		routeDialogue(hits, terms("when did Jo and Li arrive"))
		assert.Equal(t, "Li", hits[1].message.Speaker)
		assert.Equal(t, "last week", hits[1].message.Text)
	}
}

func TestIndependentPassages(t *testing.T) {
	hits := []candidate{
		{stream: "a", message: Message{ID: "3", Speaker: "manual"}},
		{stream: "b", message: Message{ID: "1", Speaker: "notes"}},
		{stream: "a", message: Message{ID: "1", Speaker: "manual"}},
		{stream: "b", message: Message{ID: "2", Speaker: "notes"}},
		{stream: "b", message: Message{ID: "3", Speaker: "notes"}},
		{stream: "a", message: Message{ID: "2", Speaker: "manual"}},
	}
	want := append([]candidate(nil), hits...)
	for i, p := range []int{2, 4, 0, 5, 6, 1} {
		want[i].position = p
	}
	rankDialogue(hits, terms("manual"))
	assert.Equal(t, want, hits)
}

func packMessages(hits []candidate, query []string, limit int) string {
	return renderMessages(selectMeasured(hits, query, limit, nil))
}
