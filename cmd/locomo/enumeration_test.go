package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNearestGroup(t *testing.T) {
	vs := [][]float32{{1, 0}, {0, 1}}
	require.True(t, nearestGroup([]float32{5, 1}, vs, 1))
	require.False(t, nearestGroup([]float32{1, 5}, vs, 1))
}
