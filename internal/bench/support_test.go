package bench

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWindows(t *testing.T) {
	require.Empty(t, windows(" \n"))
	require.Len(t, windows(strings.Repeat("a ", 110)), 1)
	parts := windows(strings.Repeat("a ", 111))
	require.Len(t, parts, 2)
	require.Len(t, strings.Fields(parts[1]), 31)
	require.Equal(t, []string{strings.Repeat("字", 160) + " 字"}, windows(strings.Repeat("字", 161)))
}
