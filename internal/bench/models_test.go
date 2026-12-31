package bench

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testModels(t *testing.T, budget float64) *models {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("OPENAI", "test")
	db, err := openResponses()
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	return openModels(db, budget)
}

func TestCachedGrades(t *testing.T) {
	m := testModels(t, 0)
	// Frozen keys from the original single-answer prompts, including the repair suffix.
	for key, value := range map[string]string{
		"9a38ea0ebb6bbfefae507b76796bc081019db19119ef1a67bc6b9fbf3723f023": `{"correct":[true]}`,
		"31132793ebc310f837c7078b351c8315617a544602b362d8fcb917be6f60bf5f": `{"correct":false}`,
	} {
		_, err := m.db.Exec("INSERT INTO responses VALUES(?,?)", key, []byte(value))
		require.NoError(t, err)
	}
	score, err := m.grade(t.Context(), "locomo", Case{Question: "Q", Category: 5}, "no")
	assert.NoError(t, err)
	assert.Equal(t, 1.0, score)
	score, err = m.grade(t.Context(), "longmemeval", Case{ID: "x_abs", Question: "Q", Reference: "A"}, "no")
	assert.NoError(t, err)
	assert.Zero(t, score)
	_, err = m.generate(t.Context(), "missing")
	assert.ErrorContains(t, err, "offline")
	calls, cost := m.usage()
	assert.Zero(t, calls)
	assert.Zero(t, cost)
}

type lunaTransport func(*http.Request) (*http.Response, error)

func (fn lunaTransport) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func TestLunaBudget(t *testing.T) {
	m := testModels(t, 1)
	assert.Equal(t, int64(99_999_999), m.limit)
	m.limit = 1_500_000
	m.client.Transport = lunaTransport(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "https://api.openai.com/v1/chat/completions", req.URL.String())
		assert.Equal(t, "Bearer test", req.Header.Get("Authorization"))
		body, err := io.ReadAll(req.Body)
		assert.NoError(t, err)
		assert.Contains(t, string(body), `"service_tier":"flex"`)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"model":"gpt-6-luna","service_tier":"flex","usage":{"prompt_tokens":100,"completion_tokens":10},"choices":[{"message":{"content":"{}"}}]}`))}, nil
	})
	for range 2 {
		out, err := m.generate(t.Context(), "test")
		assert.NoError(t, err)
		assert.Equal(t, "{}", out)
	}
	calls, cost := m.usage()
	assert.Equal(t, 1, calls)
	assert.Equal(t, 0.0000075, cost)
	m.client.Transport = lunaTransport(func(req *http.Request) (*http.Response, error) {
		return nil, io.ErrUnexpectedEOF
	})
	_, err := m.generate(t.Context(), "failed")
	assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
	_, err = m.generate(t.Context(), "next")
	assert.ErrorContains(t, err, "budget")
	calls, cost = m.usage()
	assert.Equal(t, 2, calls)
	assert.Greater(t, cost, 0.001)
	assert.Less(t, cost, 0.0015)
}

func TestQwenBudget(t *testing.T) {
	t.Setenv("OPENROUTER", "router")
	m := testModels(t, 0.00002)
	m.client.Transport = lunaTransport(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "https://openrouter.ai/api/v1/embeddings", req.URL.String())
		assert.Equal(t, "Bearer router", req.Header.Get("Authorization"))
		body, err := io.ReadAll(req.Body)
		assert.NoError(t, err)
		assert.Contains(t, string(body), `"dimensions":512`)
		assert.Contains(t, string(body), `"prompt":0.015`)
		raw := `{"model":"qwen/qwen3-embedding-8b","usage":{"cost":0.000001},"data":[{"index":0,"embedding":[` + strings.Repeat("0,", 511) + `1]}]}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))}, nil
	})
	out, err := m.embed(t.Context(), []string{"hello"})
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0], 512)
	assert.Equal(t, float32(1), out[0][511])
	_, err = m.generate(t.Context(), "test")
	assert.ErrorContains(t, err, "budget")
	calls, cost := m.usage()
	assert.Equal(t, 1, calls)
	assert.Equal(t, 0.000001, cost)
}
