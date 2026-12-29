package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlanQueries(t *testing.T) {
	assert.Empty(t, planQueries([]string{" ", ""}))
	assert.Equal(t, []string{instruction + "a", instruction + "b", instruction + "c"}, planQueries([]string{" a ", "a", "", "b", "c", "d"}))
}

func TestSpreadDates(t *testing.T) {
	hits := make([]candidate, 12)
	for i := range hits {
		hits[i].message.At = time.Unix(0, int64(i))
	}
	hits[11].message.At = time.Unix(86400, 0)
	orig := slices.Clone(hits)
	spreadDates(hits)
	for i := range 8 {
		assert.Equal(t, orig[i].message, hits[i].message)
	}
	assert.Equal(t, orig[11].message, hits[8].message)
}

func TestRecallBudget(t *testing.T) {
	hits := make([]candidate, 200)
	for i := range hits {
		hits[i].message.At = time.Unix(0, int64(i))
		hits[i].message.Text = fmt.Sprintf("Turn %03d %s.", i, strings.Repeat("日", 30))
		hits[i].message.Speaker = "Jo"
	}
	words := terms("What did Jo do?")
	first := compressDialogue(slices.Clone(hits), words, "raw-next-plan-recall")
	used := map[time.Time]bool{}
	preview := packSelected(first, false, 3072, false, false, used)
	require.NotEmpty(t, used)
	assert.LessOrEqual(t, len(preview), 3072)
	rest := slices.DeleteFunc(hits, func(h candidate) bool { return used[h.message.At] })
	note := "Prior evidence notes: Jo spoke.\n"
	follow := note + packMessages(compressDialogue(rest, words, "raw-next-plan-recall"), false, 5120-len(note), false, false)
	assert.Greater(t, len(follow), 4900)
	assert.LessOrEqual(t, len(follow), 5120)
	assert.LessOrEqual(t, len(follow)+len(preview), 8192)
	for _, h := range first {
		if used[h.message.At] {
			assert.Contains(t, preview, h.message.Text)
			assert.NotContains(t, follow, h.message.Text)
		}
	}
}
