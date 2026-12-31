package main

import (
	"strings"
	"testing"

	routing "github.com/kelindar/memo/internal/reader"
	"github.com/stretchr/testify/require"
)

func TestPacketPrompt(t *testing.T) {
	data := strings.Repeat("文", 2730) + "ab"
	for _, date := range []string{"", "2024-02-01"} {
		s, err := packetPrompt("Q", date, data)
		require.NoError(t, err)
		require.True(t, strings.HasPrefix(s, routing.Read+data+"\nQuestion"))
		require.True(t, strings.HasSuffix(s, ": Q"))
		_, err = packetPrompt("Q", date, data+"x")
		require.Error(t, err)
	}
}
