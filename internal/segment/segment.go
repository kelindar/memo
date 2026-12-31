// Package segment provides the same sentence boundaries for ingestion and caching.
package segment

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Sentences preserves punctuation and closing quotes. A period inside a
// number, identifier or URL is not a boundary. Full-width and ideographic
// terminators do not require a following space.
func Sentences(text string) []string {
	var parts []string
	start := 0
	terminal, compact := false, false
	for i, r := range text {
		if unicode.Is(unicode.STerm, r) {
			terminal = true
			compact = compact || strings.ContainsRune("。！？｡", r)
			continue
		}
		if !terminal {
			continue
		}
		if r == '"' || r == '\'' || unicode.Is(unicode.Pf, r) || unicode.Is(unicode.Pe, r) {
			continue
		}
		if compact || unicode.IsSpace(r) {
			parts = appendBounded(parts, text[start:i])
			start = i
		}
		terminal, compact = false, false
	}
	return appendBounded(parts, text[start:])
}

// Bound unpunctuated text such as logs and code without splitting UTF-8.
func appendBounded(parts []string, text string) []string {
	const limit = 4096
	text = strings.TrimSpace(text)
	for len(text) > limit {
		cut := limit
		for !utf8.RuneStart(text[cut]) {
			cut--
		}
		if i := strings.LastIndexFunc(text[:cut], unicode.IsSpace); i > limit/2 {
			cut = i
		}
		parts = append(parts, strings.TrimSpace(text[:cut]))
		text = strings.TrimSpace(text[cut:])
	}
	if text != "" {
		parts = append(parts, text)
	}
	return parts
}
