package reader

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRouting(t *testing.T) {
	for _, tc := range []struct{ mode, focused, want string }{
		{"lookup", "短い", "短い"}, {"broad", "短い", "長い"}, {"elapsed", "短い", "短い"},
		{"count", "短い", "短い"}, {"arithmetic", "短い", "短い"}, {"direct", "", "長い"}, {"source", "", "長い"}, {"verify", "", "長い"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			q := Input{Question: "質問", Evidence: Evidence{Text: "長い", Focused: tc.focused, Large: true}}
			calls := 0
			got, packet, err := q.Answer(t.Context(), func(_ context.Context, prompt string, v any) error {
				calls++
				if calls == 1 {
					require.NotContains(t, prompt, "長い")
					require.NotContains(t, prompt, "短い")
					return json.Unmarshal([]byte(`{"mode":"`+tc.mode+`"}`), v)
				}
				require.Contains(t, prompt, tc.want)
				return json.Unmarshal([]byte(`{"answer":"回答"}`), v)
			})
			require.NoError(t, err)
			require.Equal(t, "回答", got)
			require.Equal(t, tc.want, packet)
			require.Equal(t, 2, calls)
		})
	}
}

func TestReaderAbstainsOnce(t *testing.T) {
	calls := 0
	got, _, err := (Input{Question: "Où ?", Evidence: Evidence{Text: "Record"}}).Answer(t.Context(), func(_ context.Context, _ string, v any) error {
		calls++
		return json.Unmarshal([]byte(`{"answer":"Inconnu","abstain":true}`), v)
	})
	require.NoError(t, err)
	require.Equal(t, "Inconnu", got)
	require.Equal(t, 1, calls)
}

func TestDatedReading(t *testing.T) {
	for _, mode := range []string{"direct", "reason"} {
		t.Run(mode, func(t *testing.T) {
			q := Input{Question: "¿Dónde?", Date: "2026-06-01", Evidence: Evidence{Compact: true, Text: "Paquete único"}}
			var prompts []string
			got, packet, err := q.Answer(t.Context(), func(_ context.Context, prompt string, target any) error {
				prompts = append(prompts, prompt)
				switch len(prompts) {
				case 1:
					return json.Unmarshal([]byte(`{"mode":"`+mode+`"}`), target)
				case 2:
					return json.Unmarshal([]byte(`{"answer":"No sé","notes":["Madrid"],"abstain":true}`), target)
				default:
					return json.Unmarshal([]byte(`{"replacement":"Probablemente Madrid"}`), target)
				}
			})
			require.NoError(t, err)
			require.Equal(t, "Probablemente Madrid", got)
			require.Equal(t, q.Text, packet)
			require.Len(t, prompts, 3)
			require.Equal(t, datedPrompt+q.Question, prompts[0])
			require.Contains(t, prompts[1], q.Text)
			require.Contains(t, prompts[1], map[string]string{"direct": Read, "reason": Reason}[mode])
			require.NotContains(t, prompts[2], q.Text)
			require.Contains(t, prompts[2], datedReview)
			require.Contains(t, prompts[2], "Madrid")
		})
	}
}

func TestDatedCorrection(t *testing.T) {
	for _, tc := range []struct{ before, after, want string }{
		{"12", "18", "18"},
		{"12", "21", "12"},
		{"12", "12", "12"},
	} {
		q := Input{Question: "何人ですか", Date: "2026-07-22", Evidence: Evidence{Compact: true, Text: "集合場所"}}
		var prompts []string
		answer, packet, err := q.Answer(t.Context(), func(_ context.Context, prompt string, target any) error {
			prompts = append(prompts, prompt)
			switch len(prompts) {
			case 1:
				require.NotContains(t, prompt, q.Text)
				return json.Unmarshal([]byte(`{"mode":"count"}`), target)
			case 2:
				require.Contains(t, prompt, q.Text)
				require.Contains(t, prompt, q.Date)
				return json.Unmarshal([]byte(`{"notes":["12人","18人"],"answer":"12"}`), target)
			default:
				require.NotContains(t, prompt, q.Text)
				return json.Unmarshal([]byte(`{"kind":"update","old":"`+tc.before+`","new":"`+tc.after+`","correction":"18"}`), target)
			}
		})
		require.NoError(t, err)
		require.Len(t, prompts, 3)
		require.Equal(t, q.Text, packet)
		require.Equal(t, tc.want, answer)
	}
}
