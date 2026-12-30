package reader

import (
	"github.com/stretchr/testify/assert"
	"strings"
	"testing"
)

func TestReviewPacket(t *testing.T) {
	records := "[2026-01-01]\nLee: hello\nJo: café\n"
	full := ReviewPacket("oui", records, 8192)
	assert.Equal(t, "Draft: \"oui\"\nRecords:\n"+records, full)
	assert.Equal(t, full, ReviewPacket("oui", records, len(full)))
	assert.Equal(t, strings.TrimSuffix(full, "Jo: café\n"), ReviewPacket("oui", records, len(full)-2))
	assert.Empty(t, ReviewPacket("oui", records, 12))
}
