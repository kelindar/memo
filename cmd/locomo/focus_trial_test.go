package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kelindar/memo"
	"github.com/stretchr/testify/assert"
)

func TestTrialKeywords(t *testing.T) {
	hits := []candidate{
		{message: memo.Message{Text: "unrelated"}, score: 1},
		{message: memo.Message{Text: "I was there"}, fact: "visited Paris", score: 1},
		{message: memo.Message{Text: "Paris Paris"}, score: 1},
	}
	addKeywords(hits, terms("Paris"))
	assert.Equal(t, 1.0, hits[0].score)
	assert.Greater(t, hits[1].score, 1.0)
	assert.Greater(t, hits[2].score, hits[1].score)
}

func TestTrialPacking(t *testing.T) {
	m := memo.Message{At: time.Date(2023, 7, 15, 0, 0, 0, 0, time.UTC), Speaker: "Jo", Text: "Café"}
	hits := make([]candidate, 17)
	for i := range hits {
		hits[i] = candidate{message: m, match: true, fact: "Visited the café"}
	}
	expected := "[Sat 2023-07-15]\n" + strings.Repeat("Jo: Café\n", 17)
	assert.Equal(t, expected, packMessages(hits, true, len(expected), true, true))
	assert.Equal(t, strings.TrimSuffix(expected, "Jo: Café\n"), packMessages(hits, true, len(expected)-1, true, true))
	assert.True(t, strings.HasSuffix(packMessages(hits, true, 8192, false, false), "Jo: Visited the café\n"))
	hits[16].match = false
	assert.Equal(t, strings.TrimSuffix(expected, "Jo: Café\n"), packMessages(hits, true, 8192, true, true))
}

func TestDiversify(t *testing.T) {
	hits := make([]candidate, 17)
	for i := range hits {
		hits[i] = candidate{message: memo.Message{Text: "repeat"}, episode: "a", score: 1}
	}
	hits[16] = candidate{message: memo.Message{Text: "new"}, episode: "b", score: .8}
	err := diversify(t.Context(), func(_ context.Context, texts []string) ([][]float32, error) {
		vectors := make([][]float32, len(texts))
		for i := range vectors {
			vectors[i] = []float32{1, 0}
		}
		vectors[16] = []float32{0, 1}
		return vectors, nil
	}, hits)
	assert.NoError(t, err)
	assert.Equal(t, "repeat", hits[0].message.Text)
	assert.Equal(t, "new", hits[1].message.Text)
	for _, h := range hits[2:] {
		assert.Equal(t, "repeat", h.message.Text)
	}
}

func TestAggregateQuery(t *testing.T) {
	for _, q := range []string{"How many trips did Lee take?", "What kind of foods did Lee recommend?", "What do Lee and Jo share?", "Which activities does Jo enjoy?"} {
		assert.True(t, aggregateQuery(terms(q)), q)
	}
	for _, q := range []string{"", "When did Lee move?", "What does Jo do?"} {
		assert.False(t, aggregateQuery(terms(q)), q)
	}
}

func TestTrialBatches(t *testing.T) {
	for _, tc := range []struct {
		variant string
		count   int
	}{{"library", 5}, {"raw-next-preserve", 20}} {
		t.Run(tc.variant, func(t *testing.T) {
			batches := trialBatches(tc.variant)
			assert.Equal(t, tc.count, batches)
			// All questions have the same text. Every position must still be scored.
			s := sample{QA: make([]question, 47)}
			seen := make([]int, len(s.QA))
			for batch := 1; batch <= batches; batch++ {
				indices, _ := trialIndices(s, 0, batch, batches)
				for _, i := range indices {
					assert.Equal(t, batch, i%batches+1)
					seen[i]++
				}
			}
			all, tag := trialIndices(s, 0, 0, batches)
			assert.Equal(t, "batch0", tag)
			assert.Len(t, all, len(s.QA))
			for i, v := range all {
				assert.Equal(t, i, v)
				assert.Equal(t, 1, seen[i])
			}
		})
	}
}
