package bench

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCompare(t *testing.T) {
	base := Scores{"locomo": {"a": 1, "b": 0}}
	r := Report{Results: map[string][]Result{"locomo": {{ID: "a", Category: 1}, {ID: "b", Score: 1, Category: 5}}}}
	stats, err := r.Compare(base)
	require.NoError(t, err)
	require.Len(t, stats, 2)
	require.Equal(t, stats[0].Before, stats[0].Score)
	require.Equal(t, []string{"a"}, stats[0].Losses)
	require.Equal(t, []string{"b"}, stats[0].Gains)
	require.Equal(t, "standard", stats[1].Name)
	require.Zero(t, stats[1].Score)
	require.Equal(t, 1.0, stats[1].Before)
	path := filepath.Join(t.TempDir(), "sample.json")
	require.NoError(t, r.Save(path))
	snapshot, err := ReadReport(path)
	require.NoError(t, err)
	require.Equal(t, r, snapshot)
	for _, id := range []string{"a", "c"} {
		r.Results["locomo"][1].ID = id
		_, err = r.Compare(base)
		require.Error(t, err)
	}
}
