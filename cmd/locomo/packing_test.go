package main

import (
	"strings"
	"testing"
	"time"

	"github.com/kelindar/memo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveDates(t *testing.T) {
	at := time.Date(2024, 3, 31, 0, 0, 0, 0, time.UTC)
	assert.Equal(t, "Yesterday (2024-03-30) and tomorrow (2024-04-01)", resolveDates("Yesterday and tomorrow", at))
	assert.Equal(t, "previous month (2024-02), next year (2025)", resolveDates("previous month, next year", at))
	assert.Equal(t, "last week (2024-03-18 to 2024-03-24), last weekend", resolveDates("last week, last weekend", at))
}

func TestPacking(t *testing.T) {
	at := time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)
	earlier := at.AddDate(0, 0, -1)
	dates := map[string]string{"a": "2024-03-01", "b": "2024-02-29"}
	episodes := []memo.Episode{
		{Sources: []string{"a"}, Start: at, End: at, Narrative: "yesterday"},
		{Sources: []string{"a"}, Start: at, End: at, Narrative: strings.Repeat("x", budget-20)},
		{Sources: []string{"b", "a"}, Start: earlier, End: at, Narrative: "tomorrow"},
	}
	texts, err := packing(episodes, dates)
	require.NoError(t, err)
	first := "[2024-03-01] yesterday\n"
	resolved := "[2024-03-01] yesterday (2024-02-29)\n"
	prior := "[2024-02-29 to 2024-03-01] tomorrow\n"
	assert.Equal(t, []string{first, resolved, prior + first, prior + resolved}, texts)
	assert.Equal(t, "yesterday", episodes[0].Narrative)
}
