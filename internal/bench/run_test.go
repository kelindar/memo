package bench

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSmokeSamples(t *testing.T) {
	var rows []Result
	for i := range 500 {
		kind := "common"
		if i < 100 {
			kind = "rare"
		}
		rows = append(rows, Result{ID: strconv.Itoa(i), Kind: kind, Score: float64(i%5) / 4})
	}
	selected, err := sample("longmemeval", rows, 200)
	require.NoError(t, err)
	slices.Reverse(rows)
	again, err := sample("longmemeval", rows, 200)
	require.NoError(t, err)
	require.Equal(t, selected, again)
	rare, misses := 0, 0
	for _, r := range selected {
		i, _ := strconv.Atoi(r.ID)
		if i < 100 {
			rare++
		}
		if r.Score == 0 {
			misses++
		}
	}
	require.Equal(t, 40, rare)
	require.Equal(t, 40, misses)
	r := Report{Results: map[string][]Result{"longmemeval": rows}}
	require.True(t, r.Full())
	require.Error(t, r.Freeze())
	r.Internal = true
	require.False(t, r.Full())
}

func TestWholeHistories(t *testing.T) {
	var rows []Result
	for i := range 10 {
		for j := range 20 {
			rows = append(rows, Result{ID: fmt.Sprintf("10M/%d/%d/%d", i, j/2, j%2), Kind: "general"})
		}
	}
	selected, err := sample("beam10M", rows, 100)
	require.NoError(t, err)
	counts := map[string]int{}
	for _, r := range selected {
		counts[r.ID[:5]]++
	}
	require.Len(t, counts, 5)
	for _, n := range counts {
		require.Equal(t, 20, n)
	}
	_, err = sample("beam10M", rows[1:], 100)
	require.Error(t, err)
}

func TestBeamDomainMix(t *testing.T) {
	var rows []Result
	for i := range 35 {
		kind := strconv.Itoa(i)
		if i < 5 {
			kind = "Coding"
		} else if i < 10 {
			kind = "Math"
		}
		for j := range 20 {
			rows = append(rows, Result{ID: fmt.Sprintf("1M/%d/%d/%d", i, j/2, j%2), Kind: kind})
		}
	}
	selected, err := sample("beam1M", rows, sampleSizes["beam1M"])
	require.NoError(t, err)
	var counts [3]int
	for _, r := range selected {
		var history int
		_, err := fmt.Sscanf(r.ID, "1M/%d/", &history)
		require.NoError(t, err)
		counts[min(history/5, 2)]++
	}
	require.Equal(t, [3]int{20, 20, 100}, counts)
}

func TestBudget(t *testing.T) {
	for _, budget := range []float64{-0.01, 0.1, math.NaN()} {
		_, err := Run(t.Context(), nil, Options{Budget: budget})
		require.ErrorContains(t, err, "budget")
	}
}
