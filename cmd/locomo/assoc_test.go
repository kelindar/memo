package main

import (
	"slices"
	"testing"
	"time"

	"github.com/kelindar/memo"
	"github.com/stretchr/testify/require"
)

func TestPruneMessages(t *testing.T) {
	at := time.Now()
	page := []memo.Message{
		{ID: "x", Speaker: "Jo", At: at, Text: "Hi! Tea."},
		{ID: "y", Speaker: "Li", At: at, Text: "Hi!"},
		{ID: "z", Speaker: "Li", At: at, Text: "Tea.  Coffee."},
	}
	original := slices.Clone(page)
	got, err := pruneMessages(page, map[string]byte{"Hi!": 8, "Tea.": 1, "Coffee.": 255})
	require.NoError(t, err)
	require.Equal(t, []memo.Message{{ID: "x", Speaker: "Jo", At: at, Text: "Tea."}, page[2]}, got)
	require.Equal(t, original, page)
	_, err = pruneMessages(page, nil)
	require.ErrorContains(t, err, "missing classification")
}
