package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVettedExample(t *testing.T) {
	for _, tc := range []struct {
		filler bool
		score  float64
		accept bool
	}{
		{true, .95, true}, {true, .94, false}, {true, .01, false}, {false, .05, true}, {false, .98, false}, {false, .5, false},
	} {
		require.Equal(t, tc.accept, vettedExample{Filler: tc.filler, Probability: tc.score}.accepted())
	}
}
