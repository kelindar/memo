package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kelindar/memo"
	"github.com/stretchr/testify/assert"
)

func TestContextInputs(t *testing.T) {
	msgs := []memo.Message{{At: time.Unix(10, 0)}, {At: time.Unix(10, 1)}, {At: time.Unix(10, 2)}, {At: time.Unix(20, 0)}}
	texts := []string{"a", "b", "c", "d"}
	assert.Equal(t, []string{"a", "a\nb", "b\nc", "d"}, contextInputs(msgs, texts))
	assert.Equal(t, []string{"a", "b", "c", "d"}, texts)
}

func TestExtractSentence(t *testing.T) {
	q := terms("What did Jo cook?")
	assert.Equal(t, "I cook pasta.", extractSentence("So nice to hear all your news. I cook pasta. What about you?", q))
	assert.Equal(t, "I went to Rome last week.", extractSentence("Wow! I went to Rome last week. Did you have fun?", q))
	assert.Equal(t, "Only one.", extractSentence("Only one.", q))
}

func TestRankDialogue(t *testing.T) {
	hits := []candidate{
		{message: memo.Message{Speaker: "Bo", At: time.Unix(1, 0)}},
		{message: memo.Message{Speaker: "Jo", At: time.Unix(2, 0)}},
		{message: memo.Message{Speaker: "Jo", At: time.Unix(2, 1)}},
	}
	rankDialogue(hits, terms("What did Jo buy?"))
	assert.Equal(t, "Jo", hits[0].message.Speaker)
	assert.Equal(t, "Bo", hits[2].message.Speaker)
}

func TestRouteDialogue(t *testing.T) {
	for _, tc := range []struct {
		q      string
		second int
	}{
		{"Which books did Jo read?", 3},
		{"What do Jo and Bo share?", 3},
		{"When did Jo travel?", 0},
		{"Who called Jo?", 1},
	} {
		t.Run(tc.q, func(t *testing.T) {
			var hits []candidate
			for i := range 4 {
				m := memo.Message{ID: fmt.Sprint(i), Speaker: "Jo", At: time.Unix(1, int64(i))}
				if i == 3 {
					m.At = time.Unix(2, 0)
					m.Speaker = "Bo"
					m.Text = "Yesterday"
				}
				hits = append(hits, candidate{message: m})
			}
			routeDialogue(hits, terms(tc.q))
			assert.Equal(t, fmt.Sprint(tc.second), hits[1].message.ID)
		})
	}
}

func TestDialoguePacking(t *testing.T) {
	t.Run("named speaker window", func(t *testing.T) {
		var hits []candidate
		for i := range 25 {
			speaker := "Jo"
			if i == 7 || i == 8 {
				speaker = "Bo"
			}
			hits = append(hits, candidate{message: memo.Message{At: time.Unix(1, int64(i)), Speaker: speaker, Text: fmt.Sprintf("Extra%d. I like pasta.", i)}})
		}
		hits[8].message.Text = "Extra8. Pasta today? I like pasta."
		got := packDialogue(slices.Clone(hits), terms("Does Jo like pasta?"), "raw-pack-selective")
		assert.Equal(t, got, packDialogue(hits, terms("Does Jo like pasta?"), "raw-pack-duo"))
		assert.Contains(t, got, "Extra7.")
		assert.NotContains(t, got, "Extra8.")
		assert.Contains(t, got, "Extra23.")
		assert.NotContains(t, got, "Extra24.")
	})
	t.Run("two original sentences", func(t *testing.T) {
		text := "Great! I went to Rome. Last April. Nice."
		assert.Equal(t, "I went to Rome.", selectSentences(text, terms("Rome"), false))
		assert.Equal(t, "I went to Rome. Last April.", selectSentences(text, terms("Rome"), true))
	})
	t.Run("stronger reply", func(t *testing.T) {
		hits := []candidate{
			{message: memo.Message{At: time.Unix(1, 1), Speaker: "Bo", Text: "Yes!"}},
			{message: memo.Message{At: time.Unix(1, 0), Speaker: "Jo", Text: "Rome?"}},
			{message: memo.Message{At: time.Unix(2, 0), Speaker: "Jo", Text: "Later."}},
		}
		assert.Equal(t, map[int]int{0: 1, 1: 0}, replyPairs(hits))
		assert.Equal(t, "[1970-01-01]\nJo: Rome?\nBo: Yes!\nJo: Later.\n", packDialogue(hits, nil, "raw-pack-pairs"))
	})
	t.Run("pair must fit together", func(t *testing.T) {
		hits := []candidate{
			{message: memo.Message{At: time.Unix(1, 0), Speaker: "Jo", Text: strings.Repeat("a", 8170) + "?"}},
			{message: memo.Message{At: time.Unix(1, 1), Speaker: "Bo", Text: "Yes!"}},
		}
		assert.Empty(t, packDialogue(hits, nil, "raw-pack-all"))
	})
}

func TestSentenceWindow(t *testing.T) {
	text := "First trip. Found support. Good times. Last day."
	assert.Equal(t, "First trip. Found support.", sentenceWindow(text, terms("trip")))
	assert.Equal(t, "Found support. Good times.", sentenceWindow(text, terms("times")))
	assert.Equal(t, "Good times. Last day.", sentenceWindow(text, terms("day")))
}
