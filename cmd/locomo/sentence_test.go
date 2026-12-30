package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"

	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSentenceIndex(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.Mkdir(".locomo", 0700))
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	calls := 0
	http.DefaultTransport = transport(func(req *http.Request) (*http.Response, error) {
		calls++
		assert.Equal(t, "https://api.openai.com/v1/decisions", req.URL.String())
		assert.Equal(t, "Bearer direct", req.Header.Get("Authorization"))
		var params struct {
			Input, Model string
			Questions    []struct{ Name string }
		}
		require.NoError(t, json.NewDecoder(req.Body).Decode(&params))
		assert.Len(t, params.Questions, 3)
		assert.Equal(t, "gpt-6-luna", params.Model)
		assert.NotContains(t, params.Input, "unseen query")
		reply := `{"answers":[{"name":"m2","type":"refusal"},{"name":"m0","probability":0.49},{"name":"m1","probability":0.5}],"usage":{"input_tokens":100}}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})
	s := sample{Conversation: map[string]json.RawMessage{
		"session_1":           json.RawMessage(`[{"speaker":"Jo","text":"Nice! I played violin."},{"speaker":"Mo","text":"Really?"}]`),
		"session_1_date_time": json.RawMessage(`"3:04 pm on 2 January, 2023"`),
	}, QA: []question{{Question: "unseen query"}}}
	docs, err := passages(s, true)
	require.NoError(t, err)
	r := router{openAI: "direct", key: "other", limit: 10000000}
	picked, refused, err := r.remember(t.Context(), docs)
	require.NoError(t, err)
	assert.Equal(t, 1, refused)
	assert.Equal(t, docs[1:], picked)
	assert.Equal(t, 1, calls)
}

func TestSentencePacking(t *testing.T) {
	hits := make([]candidate, 19)
	for i := range hits {
		hits[i].message.At = time.Unix(0, int64(i))
		hits[i].message.Text = "We played golf. I like music."
		hits[i].message.Speaker = "Jo"
		hits[i].fact = "I like music."
	}
	hits[17].fact = ""
	packed := compressDialogue(slices.Clone(hits), terms("golf"), "raw-next-sentence-gate")
	assert.Equal(t, hits[15].message.Text, packed[15].message.Text)
	assert.Equal(t, "I like music.", packed[16].message.Text)
	assert.Equal(t, "We played golf.", packed[17].message.Text)
	assert.Equal(t, "We played golf.", compressDialogue(hits, terms("golf"), "raw-next-sentence-rank")[16].message.Text)
}

func TestSentenceVector(t *testing.T) {
	v := sentenceVector{peaks: []float32{1, 0.25}, values: make([]int8, 512)}
	v.values[0] = 127
	v.values[256] = -127
	query := make([]float32, 4096)
	query[0], query[256], query[512] = 1, -0.25, 20
	assert.InDelta(t, 1, v.similarity(query), 1e-6)
}
