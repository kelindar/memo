package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecision(t *testing.T) {
	for _, tc := range []struct {
		name, answers, want string
		check               bool
	}{
		{"route", `[{"name":"window","choice":"16"},{"name":"memory","choice":"sources"}]`, "sources-16kib", false},
		{"missing", `[{"name":"window","choice":"16"}]`, "", false},
		{"invalid", `[{"name":"window","choice":"4"},{"name":"memory","choice":"other"}]`, "", false},
		{"retry", `[{"name":"action","choice":"expand"}]`, "expand", true},
		{"accept", `[{"name":"action","choice":"keep"}]`, "keep", true},
		{"refused", `[{"name":"action","type":"refusal"}]`, "refusal", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var d decision
			require.NoError(t, json.Unmarshal([]byte(tc.answers), &d.Answers))
			got, err := d.selection(tc.check)
			if tc.want == "" {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestPackingDecision(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{`[{"name":"packing","choice":"caption"}]`, "caption"},
		{`[{"name":"packing","choice":"window"}]`, "window"},
		{`[{"name":"packing","choice":"library"}]`, "library"},
		{`[{"type":"refusal"}]`, "library"},
		{`[{"name":"packing","choice":"other"}]`, ""},
	} {
		t.Run(tc.input, func(t *testing.T) {
			var d decision
			require.NoError(t, json.Unmarshal([]byte(tc.input), &d.Answers))
			got, err := d.packing()
			if tc.want == "" {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestPreservation(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.Mkdir(".locomo", 0700))
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	calls := 0
	http.DefaultTransport = transport(func(req *http.Request) (*http.Response, error) {
		calls++
		assert.Equal(t, "https://api.openai.com/v1/decisions", req.URL.String())
		assert.Equal(t, "Bearer direct", req.Header.Get("Authorization"))
		var body struct {
			Model, Input string
			Questions    []struct{ Name string }
		}
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		assert.Equal(t, "gpt-6-luna", body.Model)
		assert.Len(t, body.Questions, 3)
		assert.Contains(t, body.Input, "m0 {First.} Detail.")
		reply := `{"answers":[{"name":"m2","probability":0.49},{"name":"m0","probability":0.5},{"name":"m1","type":"refusal"}],"usage":{"input_tokens":100}}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})
	originals := make([]candidate, 19)
	for i := range originals {
		originals[i].message.Text = "First."
	}
	for i := 16; i < 19; i++ {
		originals[i].message.Text += " Detail."
	}
	for _, r := range []*router{{openAI: "direct", key: "other", limit: 10000000}, {}} {
		packed := slices.Clone(originals)
		for i := 16; i < 19; i++ {
			packed[i].message.Text = "First."
			packed[i].fact = "First."
		}
		require.NoError(t, r.preserve(t.Context(), "What happened?", originals, packed))
		assert.Equal(t, 1, r.refused)
		assert.Equal(t, 1, r.restored)
		assert.Equal(t, "First. Detail.", packed[16].fact)
		assert.Equal(t, "First.", packed[17].fact)
		assert.Equal(t, "First.", packed[18].fact)
		assert.Contains(t, packMessages(packed, false, 8192, false, false), "First. Detail.")
	}
	assert.Equal(t, 1, calls)
}
