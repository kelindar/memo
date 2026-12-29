package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kelindar/memo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRerank(t *testing.T) {
	var episodes []memo.Episode
	for i := 1; i <= 21; i++ {
		episodes = append(episodes, memo.Episode{Sources: []string{"a"}, Narrative: fmt.Sprintf("record %d", i)})
	}
	response := `{"ids":[20,2]}`
	generate := func(_ context.Context, prompt string) (string, error) {
		assert.Contains(t, prompt, "20. [today] record 20")
		assert.NotContains(t, prompt, "record 21")
		return response, nil
	}
	dates := map[string]string{"a": "today"}
	texts, err := rerank(t.Context(), episodes, "Which records?", dates, generate)
	require.NoError(t, err)
	require.Len(t, texts, 2)
	assert.True(t, strings.HasPrefix(texts[0], "[today] record 1\n[today] record 2\n"))
	assert.True(t, strings.HasPrefix(texts[1], "[today] record 20\n[today] record 2\n[today] record 1\n[today] record 3\n"))
	assert.True(t, strings.HasSuffix(texts[1], "[today] record 21\n"))
	assert.Len(t, texts[1], len(texts[0]))
	for _, response = range []string{`{}`, `{"ids":[21]}`, `{"ids":[0]}`, `{"ids":[1,1]}`} {
		_, err := rerank(t.Context(), episodes, "Which records?", dates, generate)
		assert.Error(t, err)
	}
}

func TestWindows(t *testing.T) {
	e := memo.Episode{Narrative: strings.Repeat("x", 4000), Sources: []string{"1"}}
	texts, err := windows([]memo.Episode{e, e, e, e, e}, map[string]string{"1": "today"})
	require.NoError(t, err)
	require.Len(t, texts, 3)
	block := "[today] " + e.Narrative + "\n"
	assert.Equal(t, []string{block, strings.Repeat(block, 2), strings.Repeat(block, 4)}, texts)
	assert.True(t, abstained(" Not enough information."))
	assert.False(t, abstained("She said there was not enough information."))
}

func TestVariants(t *testing.T) {
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	episodes := []memo.Episode{
		{ID: "a", Start: day, Sources: []string{"1", "2"}, Narrative: "first", Messages: []memo.Message{{ID: "1", Speaker: "A", Text: "unrelated"}, {ID: "2", Speaker: "B", Text: "tulips"}}},
		{ID: "b", Start: day, Sources: []string{"3"}, Narrative: "second", Messages: []memo.Message{{ID: "3", Speaker: "C", Text: "budget"}}},
		{ID: "c", Start: day.AddDate(0, 0, 1), Sources: []string{"4"}, Narrative: "third", Messages: []memo.Message{{ID: "4", Speaker: "D", Text: "flowers"}}},
	}
	ranked, _ := rank(episodes, "flowers")
	assert.Equal(t, "c", ranked[0].ID)
	ranked, _ = rank(episodes, "absent")
	assert.Equal(t, episodes, ranked)
	assert.Equal(t, "c", diverse(episodes)[1].ID)
	texts, err := contexts(episodes, "tulips", map[string]string{"1": "d1", "2": "d1", "3": "d1", "4": "d2"})
	require.NoError(t, err)
	require.Len(t, texts, len(variants))
	assert.Equal(t, "[d1] first\n[d1] second\n[d2] third\n", texts[0])
	assert.Contains(t, texts[1], "A: unrelated")
	assert.Contains(t, texts[3], "B: tulips")
	assert.NotContains(t, texts[3], "A: unrelated")
	dates := map[string]string{"1": "d0", "2": "d1", "3": "d1", "4": "d2"}
	for _, question := range []string{"When did B buy tulips?", "What did B say about tulips?"} {
		text, err := pack(compose(evidence(episodes, nil, false), question), dates)
		require.NoError(t, err)
		assert.Equal(t, "[d1] B: tulips\n[d1] second\n[d2] third\n", text)
	}
	text, err := pack(compose(evidence(episodes, nil, false), "Who bought tulips?"), dates)
	require.NoError(t, err)
	assert.Equal(t, "[d0 to d1] first\n[d1] second\n[d2] third\n", text)
	assert.Equal(t, "first", episodes[0].Narrative)
}
