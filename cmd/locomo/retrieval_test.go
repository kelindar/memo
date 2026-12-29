package main

import (
	"testing"
	"time"

	"github.com/kelindar/memo"
	"github.com/stretchr/testify/assert"
)

func TestPoolRanks(t *testing.T) {
	// The third hit is adjacent to the first but has lower independent rank.
	h := []candidate{
		{message: memo.Message{At: time.Unix(1, 0)}, score: 1. / 61},
		{message: memo.Message{At: time.Unix(2, 0)}, score: 1. / 62},
		{message: memo.Message{At: time.Unix(1, 1)}, score: 1. / 63},
	}
	v := [][]float32{{1, 0}, {.2, 1}, {0, 1}}
	poolRanks(h, v, []float32{1, 0})
	assert.InDelta(t, 1./61, h[0].score, 1e-12)
	assert.InDelta(t, (1./62+1./63)/2, h[2].score, 1e-12)
	assert.Equal(t, []float32{0, 1}, v[2])
}

func TestBridgeWords(t *testing.T) {
	h := make([]candidate, 8)
	h[0].message.Text = "Rome pottery pottery solitary"
	h[6].message.Text = "festival"
	h[7].message.Text = "pottery Rome"
	assert.Equal(t, []string{"pottery"}, bridgeWords(h, terms("Rome")))
	expandKeywords(h, terms("Rome"))
	assert.Equal(t, "pottery Rome", h[1].message.Text)
}

func TestAdaptiveEvidence(t *testing.T) {
	h := []candidate{
		{message: memo.Message{At: time.Unix(1, 0), Speaker: "Jo", Text: "Great! I visited Rome."}},
		{message: memo.Message{At: time.Unix(1, 1), Speaker: "Bo", Text: "Yes!"}},
		{message: memo.Message{At: time.Unix(2, 0), Speaker: "Jo", Text: "Unrelated."}},
		{message: memo.Message{At: time.Unix(3, 0), Speaker: "Bo", Text: "Yes!"}},
	}
	ranks := map[time.Time]float64{time.Unix(1, 0): 1. / 61, time.Unix(3, 0): 1. / 62}
	got := adaptiveEvidence(h, ranks, terms("Did Jo visit Rome?"))
	assert.Equal(t, "[1970-01-01]\nJo: Great! I visited Rome.\nBo: Yes!\n", got)
}
