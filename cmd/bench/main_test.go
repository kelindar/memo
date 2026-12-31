package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSelectSuites(t *testing.T) {
	all, err := selectSuites(nil)
	require.NoError(t, err)
	require.Len(t, all, 6)
	ds, err := selectSuites([]string{"beam", "beam1m", "support"})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"beam1M", "beam10M", "supportbench"}, ds)
	_, err = selectSuites([]string{"unknown"})
	require.Error(t, err)
}

func TestOfflineDefault(t *testing.T) {
	cmd, _, err := command().Find([]string{"run"})
	require.NoError(t, err)
	budget, err := cmd.Flags().GetFloat64("budget")
	require.NoError(t, err)
	require.Zero(t, budget)
	full, err := cmd.Flags().GetBool("full")
	require.NoError(t, err)
	require.False(t, full)
}
