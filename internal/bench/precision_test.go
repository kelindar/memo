package bench

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPrecision(t *testing.T) {
	scope := []string{"domain:code"}
	seed := []belief{
		{ID: "p", User: "test-user", Scope: scope, Pinned: true},
		{ID: "q", User: "test-user", Scope: scope, Pinned: true, Type: "open_question"},
		{ID: "other", User: "other-user", Scope: scope},
		{ID: "private", User: "test-user", Scope: []string{"private"}},
		{ID: "old", User: "test-user", Scope: scope, Superseded: "new"},
		{ID: "new", User: "test-user", Scope: scope, Participants: []string{"other", "private", "old", "q", "link"}},
		{ID: "link", User: "test-user", Scope: scope, Participants: []string{"extra"}},
		{ID: "extra", User: "test-user", Scope: scope},
	}
	t.Run("session writes", func(t *testing.T) {
		start := precisionCase{CaseID: "start", Scope: scope, CreateBeliefAtTurn: &seed[0]}
		start.Expect.PinnedFacts.MustExclude = []string{"p"}
		next := precisionCase{CaseID: "next", Scope: scope}
		next.Expect.PinnedFacts.MustInclude = []string{"p"}
		cases := []precisionCase{start, next}
		all, err := runPrecision(t.Context(), nil, nil, nil, cases)
		require.NoError(t, err)
		require.Len(t, all, 2)
		assert.Equal(t, 1.0, all[0].Score)
		assert.Equal(t, 1.0, all[1].Score)
		selected, err := runPrecision(t.Context(), nil, map[string]float64{"next": 0}, nil, cases)
		require.NoError(t, err)
		assert.Equal(t, all[1:], selected)
	})
	t.Run("scoped participants", func(t *testing.T) {
		c := precisionCase{Scope: scope}
		v := c.view(seed)
		require.Equal(t, []string{"new", "link", "extra"}, v.ids)
		assert.Equal(t, []string{"p"}, v.pinned)
		assert.Equal(t, []string{"q"}, v.questions)
		v.relevant = []string{"new"}
		v.expand()
		assert.Equal(t, []string{"new", "link"}, v.relevant)
	})
	t.Run("pinned budget", func(t *testing.T) {
		c := precisionCase{Scope: scope}
		c.Budget.MaxBeliefs = new(1)
		v := c.view(seed)
		require.Empty(t, v.ids)
		assert.Equal(t, []string{"p"}, v.pinned)
		c.Budget.MaxBeliefs = new(0)
		assert.Empty(t, c.view(seed).pinned)
	})
	t.Run("explicit empty expectation", func(t *testing.T) {
		var c precisionCase
		require.NoError(t, json.Unmarshal([]byte(`{"expect":{"relevantBeliefs":{"mustInclude":["p"],"shouldOnlyInclude":[]}}}`), &c))
		v := beliefView{pinned: []string{"p"}}
		assert.True(t, c.matches(v))
		v.relevant = []string{"new"}
		assert.False(t, c.matches(v))
		c.Expect.RelevantBeliefs.ShouldOnlyInclude = nil
		assert.True(t, c.matches(v))
		c.Expect.NoiseCheck.MustNotSurface = []string{"new"}
		assert.False(t, c.matches(v))
	})
}
