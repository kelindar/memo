package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func cached(t *testing.T, prompt, response string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(".locomo", 0700))
	path := fmt.Sprintf(".locomo/%x.json", sha256.Sum256([]byte(model+"\n"+prompt)))
	require.NoError(t, os.WriteFile(path, []byte(response), 0600))
}

func TestReader(t *testing.T) {
	t.Chdir(t.TempDir())
	cached(t, "missing\nReturn one nonempty string in the answer field.", "{\"answer\":\"repaired\"}")
	got, err := new(router).read(t.Context(), model, "missing")
	require.NoError(t, err)
	assert.Equal(t, "repaired", got)
	assert.NotEqual(t, cachePath(model, "question"), cachePath(nano, "question"))
	s := sample{ID: "test", QA: []question{{Question: "When?", Answer: "secret", Evidence: []string{"D1:2"}}}}
	require.NoError(t, os.MkdirAll(".locomo/qa", 0700))
	require.NoError(t, os.WriteFile(".locomo/qa/full-test.json", []byte(`["dated records"]`), 0600))
	cached(t, readPrompt("dated records", "When?"), `{"answer":"Tuesday"}`)
	require.NoError(t, answer(t.Context(), &router{}, []sample{s}, "full", 0))
	data, err := os.ReadFile(".locomo/qa/full-test.answers")
	require.NoError(t, err)
	assert.JSONEq(t, `["Tuesday"]`, string(data))
}
