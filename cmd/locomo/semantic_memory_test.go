package main

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSemanticGroups(t *testing.T) {
	makeTurns := func(angles ...float64) ([]passage, [][]float32) {
		turns := make([]passage, len(angles))
		vectors := make([][]float32, len(angles))
		for i, a := range angles {
			turns[i].msg.At = time.Unix(10, int64(i))
			v := make([]float32, 512)
			v[0], v[1] = 2*float32(math.Cos(a*math.Pi/180)), 2*float32(math.Sin(a*math.Pi/180))
			vectors[i] = v
		}
		return turns, vectors
	}
	for _, tc := range []struct {
		name  string
		sizes []int
	}{
		{"adjacent", []int{3}},
		{"centroid", []int{2, 1}},
		{"retain", []int{2, 1}},
		{"adaptive", []int{2, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turns, vectors := makeTurns(0, 30, 70)
			groups, centers := semanticGroups(turns, vectors, "raw-next-unit-"+tc.name)
			require.Len(t, groups, len(tc.sizes))
			require.Len(t, centers, len(tc.sizes))
			for i, n := range tc.sizes {
				assert.Len(t, groups[i], n)
				assert.Len(t, centers[i], 512)
				assert.InDelta(t, 1, math.Hypot(float64(centers[i][0]), float64(centers[i][1])), 1e-6)
			}
			assert.Equal(t, float32(2), vectors[0][0])
		})
	}
	t.Run("session and size limits", func(t *testing.T) {
		turns, vectors := makeTurns(0, 0, 0, 0, 0, 0, 0, 0)
		turns[7].msg.At = time.Unix(100, 0)
		groups, _ := semanticGroups(turns, vectors, "raw-next-unit-adaptive")
		require.Len(t, groups, 3)
		assert.Len(t, groups[0], 6)
		assert.Len(t, groups[1], 1)
		assert.Len(t, groups[2], 1)
	})
}
