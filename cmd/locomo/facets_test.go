package main

import (
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestReviewPacket(t *testing.T) {
	records := "[2024-01-01]\n人: 你好！\n" + strings.Repeat("名: 記録\n", 1500)
	packet := reviewPacket("датa", records)
	require.LessOrEqual(t, len(packet), 8192)
	require.True(t, utf8.ValidString(packet))
	require.Contains(t, packet, "人: 你好！")
	require.True(t, strings.HasSuffix(packet, "名: 記録\n"))
	require.Empty(t, reviewPacket(strings.Repeat("人", 2000), records))
}
