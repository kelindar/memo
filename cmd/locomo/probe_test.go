package main

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInferQuestion(t *testing.T) {
	for _, tc := range []struct {
		q     string
		infer bool
	}{
		{"Would she attend?", true}, {"Is it likely?", true}, {"How many events did she attend?", false}, {"When did he rethink it?", false},
	} {
		t.Run(tc.q, func(t *testing.T) { assert.Equal(t, tc.infer, inferQuestion(tc.q)) })
	}
}

func TestRetryDecision(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.Mkdir(".locomo", 0700))
	var r router
	p := trialTrace{Answer: "Not enough information", Evidence: "dated record"}
	const q = "Would it help?"
	path := cachePath(model, trialPrompt+p.Evidence+"\nQuestion: "+q)
	require.NoError(t, os.WriteFile(path, []byte(`{"Answer":"Not enough information","Notes":["one","two"]}`), 0600))
	for _, tc := range []struct {
		kind, suffix, vote string
		retry              bool
	}{
		{"question", "", "{\"type\":\"refusal\"}", false},
		{"notes", "\nReader notes:\none\ntwo", `{"name":"m0","probability":0.5}`, true},
		{"evidence", "\nDated records:\ndated record", `{"name":"m0","probability":0.49}`, false},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			body, err := json.Marshal(map[string]any{"model": "gpt-6-luna", "input": "Question: " + q + tc.suffix, "questions": []map[string]string{{"instructions": retryPredicate, "name": "m0", "type": "predicate"}}})
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(cachePath("decisions", string(body)), []byte("["+tc.vote+"]"), 0600))
			retry, err := r.retryDecision(t.Context(), "probe-gate-"+tc.kind, q, p)
			require.NoError(t, err)
			assert.Equal(t, tc.retry, retry)
		})
	}
}
