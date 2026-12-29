package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFactualControl(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.MkdirAll(".locomo/qa", 0700))
	s := sample{ID: "test", QA: make([]question, 2)}
	var tr trial
	assert.ErrorIs(t, tr.loadControl(s), os.ErrNotExist)
	for _, data := range []string{`["one"]`, `["one",""]`, `invalid`} {
		require.NoError(t, os.WriteFile(".locomo/qa/episodes-test.answers", []byte(data), 0600))
		assert.Error(t, tr.loadControl(s))
	}
	require.NoError(t, os.WriteFile(".locomo/qa/episodes-test.answers", []byte(`["one","two"]`), 0600))
	require.NoError(t, tr.loadControl(s))
	assert.Equal(t, []string{"one", "two"}, tr.control)
	assert.ErrorContains(t, reportTrials([]trial{tr}), "incomplete")
	for i := range 10 {
		tr.outcomes = append(tr.outcomes, outcome{History: s.ID, Index: i, Category: 1, Correct: []bool{true, false}})
	}
	require.NoError(t, reportTrials([]trial{tr}))
	data, err := os.ReadFile(".locomo/facts.json")
	require.NoError(t, err)
	assert.Contains(t, string(data), `"Correct":[true,false]`)
	assert.NoFileExists(t, ".locomo/comparison.json")
}

func TestSelection(t *testing.T) {
	s := sample{ID: "test"}
	for i := range 100 {
		s.QA = append(s.QA, question{Question: fmt.Sprint(i), Category: i%5 + 1})
	}
	ids := selection(s, 10)
	require.Len(t, ids, 10)
	assert.Equal(t, ids, selection(s, 10))
	expanded := selection(s, 25)
	require.Len(t, expanded, 25)
	assert.Equal(t, ids, expanded[:10])
	var counts [5]int
	for _, i := range ids {
		counts[s.QA[i].Category-1]++
	}
	assert.Equal(t, [5]int{2, 2, 1, 3, 2}, counts)
	for i := range s.QA {
		s.QA[i].Category = 1
	}
	assert.Len(t, selection(s, 10), 10)
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestDirectLuna(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.Mkdir(".locomo", 0700))
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	calls := 0
	http.DefaultTransport = transport(func(req *http.Request) (*http.Response, error) {
		calls++
		body, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		reply := `{"model":"gpt-6-luna","choices":[{"message":{"content":"{}"}}],"usage":{"prompt_tokens":50,"completion_tokens":10}}`
		if req.URL.Host == "api.openai.com" {
			assert.Equal(t, "Bearer direct", req.Header.Get("Authorization"))
			assert.Contains(t, string(body), `"model":"gpt-6-luna"`)
			assert.NotContains(t, string(body), "provider")
		} else {
			assert.Equal(t, "openrouter.ai", req.URL.Host)
			assert.Equal(t, "Bearer routed", req.Header.Get("Authorization"))
			reply = `{"usage":{"cost":0.000001}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})
	r := &router{key: "routed", openAI: "direct", limit: 3000000}
	_, err := r.generate(t.Context(), "test")
	require.NoError(t, err)
	assert.EqualValues(t, 10000, r.charged)
	_, err = r.batch(t.Context(), []string{"test"})
	assert.ErrorContains(t, err, "unexpected embeddings")
	assert.EqualValues(t, 11000, r.charged)
	offline := &router{}
	out, err := offline.generate(t.Context(), "test")
	require.NoError(t, err)
	assert.Equal(t, "{}", out)
	assert.Equal(t, 2, calls)
}

func TestBudgetGuard(t *testing.T) {
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	var calls atomic.Int32
	mock := func(status int, reply string) {
		http.DefaultTransport = transport(func(_ *http.Request) (*http.Response, error) {
			calls.Add(1)
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(reply))}, nil
		})
	}
	send := func(ctx context.Context, r *router) error {
		var result struct{ Cost *float64 }
		return r.post(ctx, "embeddings", nil, &result, 1000000, &result.Cost)
	}
	t.Run("concurrent", func(t *testing.T) {
		calls.Store(0)
		mock(200, `{"cost":0.001}`)
		r := &router{limit: 100000000}
		var wg sync.WaitGroup
		for range 150 {
			wg.Go(func() { _ = send(t.Context(), r) })
		}
		wg.Wait()
		assert.EqualValues(t, 100, calls.Load())
		assert.Equal(t, r.limit, r.charged)
	})
	t.Run("retry", func(t *testing.T) {
		calls.Store(0)
		mock(503, "")
		r := &router{limit: 1000000}
		assert.ErrorContains(t, send(t.Context(), r), "budget")
		assert.EqualValues(t, 1, calls.Load())
	})
	t.Run("missing price", func(t *testing.T) {
		mock(200, "{}")
		r := &router{limit: 2000000}
		assert.ErrorContains(t, send(t.Context(), r), "cost")
		assert.ErrorContains(t, send(t.Context(), r), "budget")
	})
	t.Run("offline", func(t *testing.T) {
		calls.Store(0)
		assert.ErrorContains(t, send(t.Context(), &router{}), "budget")
		assert.Zero(t, calls.Load())
	})
	t.Run("refund", func(t *testing.T) {
		mock(200, `{"cost":0.0002}`)
		r := &router{limit: 1200000}
		require.NoError(t, send(t.Context(), r))
		require.NoError(t, send(t.Context(), r))
		assert.EqualValues(t, 400000, r.charged)
	})
}

func TestDirectTerra(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.Mkdir(".locomo", 0700))
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = transport(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "api.openai.com", req.URL.Host)
		assert.Equal(t, "Bearer direct", req.Header.Get("Authorization"))
		body, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		assert.Contains(t, string(body), `"service_tier":"flex"`)
		assert.Contains(t, string(body), `"model":"gpt-6.1-terra"`)
		reply := `{"model":"gpt-6.1-terra","service_tier":"flex","choices":[{"message":{"content":"{}"}}],"usage":{"prompt_tokens":50,"completion_tokens":10}}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})
	r := &router{key: "routed", limit: 10000000}
	_, err := r.chat(t.Context(), terra, "test")
	require.ErrorContains(t, err, "requires OPENAI")
	r.openAI = "direct"
	_, err = r.chat(t.Context(), terra, "test")
	require.NoError(t, err)
	assert.EqualValues(t, 50000, r.charged)
	assert.Equal(t, 1, r.terraCalls)
	assert.Zero(t, r.calls)
}

func TestFlexReservation(t *testing.T) {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	for _, code := range []string{"flex_unavailable", "rate_limit_exceeded"} {
		t.Run(code, func(t *testing.T) {
			http.DefaultTransport = transport(func(_ *http.Request) (*http.Response, error) {
				h := make(http.Header)
				h.Set("x-should-retry", "false")
				h.Set("retry-after-ms", "4500")
				assert.Equal(t, 4500*time.Millisecond, retryDelay(h))
				return &http.Response{StatusCode: 429, Header: h, Body: io.NopCloser(strings.NewReader(`{"error":{"code":"` + code + `"}}`))}, nil
			})
			r := router{limit: 500}
			var c completion
			err := r.post(t.Context(), "openai", nil, &c, 500, &c.Usage.Cost)
			require.Error(t, err)
			if code == "flex_unavailable" {
				assert.Zero(t, r.charged)
			} else {
				assert.EqualValues(t, 500, r.charged)
			}
		})
	}
}
