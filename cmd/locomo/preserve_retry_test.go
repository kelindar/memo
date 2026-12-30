package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPreserveOrder(t *testing.T) {
	turns := []retryTurn{
		{"a", "2020-01-03", "A", "начало", true},
		{"b", "2020-01-02", "B", "второй", true},
		{"c", "2020-01-02", "B", "другое", false},
		{"d", "2020-01-01", "A", "город", false},
	}
	order, keep := preserveOrder(turns, []int{0}, retryPlan{Keep: []int{1, 1, 2, 3, 99}, Missing: "город"})
	require.Equal(t, []int{0}, keep)
	require.Equal(t, []int{0, 3, 2, 1}, order)
	out, ids := retryPacket(turns, order, false)
	require.Equal(t, []int{3, 2, 1, 0}, ids)
	require.Equal(t, "[2020-01-01]\nA: город\n[2020-01-02]\nB: другое\nB: второй\n[2020-01-03]\nA: начало\n", out)
}

func TestRetryBudget(t *testing.T) {
	turns := []retryTurn{
		{"x", "2020-01-02", "B", strings.Repeat("é", 4085) + "x", true},
		{"y", "2020-01-01", "A", "extra", false},
	}
	packet, shown := retryPacket(turns, []int{0}, true)
	require.Len(t, packet, 8192)
	require.Equal(t, []int{0}, shown)
	order, keep := preserveOrder(turns, shown, retryPlan{Keep: []int{1}})
	text, ids := retryPacket(turns, order, false)
	require.Equal(t, keep, ids)
	require.Len(t, text, 8188)
	require.Contains(t, text, turns[0].Text)
}
