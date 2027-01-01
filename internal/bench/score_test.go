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

func TestEventOrderUsesFirstAvailableMatch(t *testing.T) {
	t.Chdir(t.TempDir())
	db, err := openResponses()
	require.NoError(t, err)
	defer db.Close()
	m := openModels(db, 0)
	c := Case{ID: "x/event_ordering/0", Rubric: []string{"a", "b", "c"}}
	// Only cache comparisons that can affect the greedy one-to-one match.
	for _, pair := range []struct{ criterion, line, verdict string }{
		{"a", "second", `{"same":false}`},
		{"b", "second", `{"same":true}`},
		{"a", "first", `{"same":true}`},
		{"c", "third", `{"same":true}`},
	} {
		key := responseKey(eventPrompt(pair.criterion, pair.line))
		_, err := db.Exec("INSERT INTO responses(key,value) VALUES(?,?)", key, pair.verdict)
		require.NoError(t, err)
	}
	score, err := m.beamScore(t.Context(), c, "second\nfirst\nthird\nother", "")
	require.NoError(t, err)
	require.Equal(t, tau(c.Rubric, []string{"b", "a", "c", "other"}), score)
}
