package bench

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTau(t *testing.T) {
	ref := []string{"a", "b", "c"}
	require.Equal(t, 1.0, tau(ref, ref))
	require.Zero(t, tau(ref, []string{"c", "b", "a"}))
	require.InDelta(t, 0.90824829, tau(ref, []string{"a"}), 1e-8)
	require.Zero(t, tau(ref, nil))
}

func TestEventPrompt(t *testing.T) {
	require.Contains(t, eventPrompt("Q&A", "<ok>"), "\n[\"Q&A\", \"<ok>\"]")
}
