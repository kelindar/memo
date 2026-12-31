package segment

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

func TestSentences(t *testing.T) {
	for text, want := range map[string][]string{
		"今日は雨。明日は？「晴れ！」次。":        {"今日は雨。", "明日は？", "「晴れ！」", "次。"},
		"متى؟  غدًا.":             {"متى؟", "غدًا."},
		"«Да!»\u00a0Нет.":         {"«Да!»", "Нет."},
		"   3.14. example.org?  ": {"3.14.", "example.org?"},
		"एक। दो॥":                 {"एक।", "दो॥"},
		" ":                       nil,
	} {
		assert.Equal(t, want, Sentences(text))
	}
}

func TestUnbroken(t *testing.T) {
	text := strings.Repeat("甲", 4000)
	parts := Sentences(text)
	assert.Equal(t, text, strings.Join(parts, ""))
	for _, part := range parts {
		assert.True(t, utf8.ValidString(part))
		assert.LessOrEqual(t, len(part), 4096)
	}
}
