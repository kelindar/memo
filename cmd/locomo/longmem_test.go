package main

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLongHistory(t *testing.T) {
	h := longHistory{
		ID: "test", Question: "Where?", Answer: "secret reference",
		Dates:    []string{"2023/05/20 (Sat) 02:21"},
		Sessions: [][]longTurn{{{"user", "Hello. There!"}, {"assistant", " "}, {"assistant", "Hello."}}},
	}
	page, err := h.page(0)
	require.NoError(t, err)
	require.Len(t, page, 2)
	assert.Equal(t, "user", page[0].Speaker)
	assert.Equal(t, "assistant", page[1].Speaker)
	assert.Equal(t, time.Date(2023, 5, 20, 2, 21, 0, 0, time.UTC), page[0].At)
	assert.True(t, page[0].At.Before(page[1].At))
	assert.NotEqual(t, page[0].ID, page[1].ID)
	groups, needed := longGroups([]longHistory{h, h}, 1)
	assert.Equal(t, [][]string{{instruction + h.Question, "user: Hello.\n", "user: There!\n", "assistant: Hello.\n"}}, groups)
	assert.Equal(t, map[int]bool{0: true}, needed)
	h.Dates[0] = "invalid"
	_, err = h.page(0)
	assert.Error(t, err)
}

func TestLongBatches(t *testing.T) {
	histories := make([]longHistory, 26)
	shared := longTurn{Role: "user", Content: "Shared"}
	turns := []longTurn{shared}
	for i := range 255 {
		turns = append(turns, longTurn{Role: "user", Content: strconv.Itoa(i)})
	}
	histories[0].Sessions = [][]longTurn{turns}
	histories[25].Sessions = [][]longTurn{{shared}}
	histories[25].Question = "New"
	groups, needed := longGroups(histories, 2)
	require.Len(t, groups, 3)
	assert.Len(t, groups[0], 128)
	assert.Equal(t, []string{"user: 254\n", instruction + "New"}, groups[2])
	assert.Equal(t, map[int]bool{0: true, 2: true}, needed)
}

func TestLongJudge(t *testing.T) {
	h := longHistory{ID: "test", Kind: "temporal-reasoning", Answer: 10}
	assert.Contains(t, h.judgePrompt("9"), "off-by-one")
	assert.Contains(t, h.judgePrompt("9"), "Reference: 10")
	h.ID += "_abs"
	assert.Contains(t, h.judgePrompt("9"), "unanswerable")
	assert.NotContains(t, h.judgePrompt("9"), "off-by-one")
}
