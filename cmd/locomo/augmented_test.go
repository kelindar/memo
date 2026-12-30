package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLinkedSummaries(t *testing.T) {
	sessions := []augSession{
		{date: "[2023-05-01]", Summary: "first"},
		{date: "[2023-05-02]", Summary: "second"},
		{date: "[2023-05-03]", Summary: "unrelated"},
	}
	t.Run("dated facts", func(t *testing.T) {
		text := "[2023-05-01] event\n[2023-05-02] event\n[2023-05-02] reply\n"
		assert.Equal(t, text+"[2023-05-02] Summary: second\n[2023-05-01] Summary: first\n", addSummaries(text, sessions))
	})
	t.Run("complete summaries only", func(t *testing.T) {
		text := "[2023-05-01]\nA: hello\n[2023-05-02]\nA: question\nB: reply\n"
		line := "[2023-05-02] Summary: second\n"
		text += strings.Repeat("é", (8192-len(text)-len(line)-1)/2) + "\n"
		assert.Equal(t, text+line, addSummaries(text, sessions))
	})
}
