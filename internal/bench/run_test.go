package bench

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSmokeSamples(t *testing.T) {
	t.Chdir("../..")
	b, err := Baseline()
	require.NoError(t, err)
	for ds, n := range map[string]int{"supportbench": 32, "longmemeval": 130, "locomo": 200, "precision": 36, "beam1M": 60, "beam10M": 60} {
		require.Len(t, b[ds], n)
	}
}

func TestBudget(t *testing.T) {
	for _, budget := range []float64{-0.01, 0.1, math.NaN()} {
		_, err := Run(t.Context(), nil, Options{Budget: budget})
		require.ErrorContains(t, err, "budget")
	}
}
