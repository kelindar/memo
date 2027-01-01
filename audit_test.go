//go:build bench

package memo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func auditVectors(t *testing.T) (testConfig, map[string][]float32, func(string), func([]Message)) {
	db, err := sql.Open("sqlite", "file:.locomo/responses.sqlite?mode=ro")
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	cache := map[string][]float32{}
	load := func(s string) {
		if cache[s] != nil {
			return
		}
		key := sha256.Sum256([]byte("qwen/qwen3-embedding-8b/512/" + s))
		var blob []byte
		require.NoError(t, db.QueryRow("SELECT value FROM vectors WHERE key=?", key[:]).Scan(&blob))
		v := make([]float32, 512)
		require.NoError(t, binary.Read(bytes.NewReader(blob), binary.LittleEndian, v))
		cache[s] = v
	}
	cfg := testConfig{Dims: 512, Embedder: EmbedBatchFunc(func(_ context.Context, texts []string) ([][]float32, error) {
		out := make([][]float32, len(texts))
		for i, s := range texts {
			out[i] = cache[s]
			if out[i] == nil {
				return nil, fmt.Errorf("uncached input")
			}
		}
		return out, nil
	})}
	warm := func(ms []Message) {
		for _, m := range ms {
			for _, s := range sentences(m.Text) {
				load(m.Speaker + ": " + s + "\n")
			}
		}
	}

	return cfg, cache, load, warm
}

// Cached vectors are loaded before timing. This exercises Record and the public
// read APIs, including the local mock object store, without any inference time.
func TestAudit(t *testing.T) {
	ctx := t.Context()
	cfg, cache, load, warm := auditVectors(t)
	var cases []struct {
		ID, Query string
		Records   []Message
	}
	data, err := os.ReadFile(".locomo/bench/plain.json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &cases))
	for _, c := range cases {
		if !strings.HasPrefix(c.ID, "session-drift-noise-10-turns-implicit-redis/") {
			continue
		}
		target, ok := map[string]string{"1": "b-kubernetes-entity", "8": "b-composition-inheritance", "9": ""}[strings.Split(c.ID, "/")[1]]
		if !ok {
			continue
		}
		warm(c.Records)
		load(queryPrefix + c.Query)
		b := testBank(t, cfg)
		for j, m := range c.Records {
			m.At = time.Unix(int64(j+1), 0).UTC()
			require.NoError(t, b.Record(ctx, m.ID, []Message{m}))
		}
		hits, err := b.rank(ctx, c.Query)
		require.NoError(t, err)
		for i, h := range hits {
			if i == 0 || h.message.ID == target {
				t.Logf("%s rank=%d id=%s score=%.5f threshold=%v", c.ID, i+1, h.message.ID, h.chunkScore, recallThreshold(hits))
			}
		}
	}
	f, err := os.Open(".locomo/bench/full/dev.jsonl")
	require.NoError(t, err)
	defer f.Close()
	dec := json.NewDecoder(f)
	var messages [][]Message
	var queries []string
	for len(queries) < 100 {
		var sample struct {
			Messages [][]Message
			Queries  map[string]string
		}
		require.NoError(t, dec.Decode(&sample))
		queries = nil
		for id, q := range sample.Queries {
			if strings.HasPrefix(id, "conv-") {
				queries = append(queries, q)
			}
		}
		messages = sample.Messages
	}
	slices.Sort(queries)
	n := 0
	for _, ms := range messages {
		warm(ms)
		n += len(ms)
	}
	for _, q := range queries {
		load(queryPrefix + q)
	}
	b := testBank(t, cfg)
	var elapsed time.Duration
	for j, ms := range messages {
		start := time.Now()
		err = b.Record(ctx, fmt.Sprint(j), ms)
		elapsed += time.Since(start)
		require.NoError(t, err)
	}
	t.Logf("%d messages %d sessions %.3fs %.1f msg/s", n, len(messages), elapsed.Seconds(), float64(n)/elapsed.Seconds())
	stats := func(label string, x []time.Duration) {
		slices.Sort(x)
		t.Logf("%s n=%d p50=%v p95=%v max=%v", label, len(x), x[(len(x)-1)/2], x[(95*len(x)-1)/100], x[len(x)-1])
	}
	var reads, pack []time.Duration
	for _, q := range queries {
		start := time.Now()
		for _, err := range b.Recall(ctx, q) {
			if err != nil {
				t.Fatal(err)
			}
		}
		reads = append(reads, time.Since(start))
		start = time.Now()
		_, err = b.Context(ctx, q)
		pack = append(pack, time.Since(start))
		require.NoError(t, err)
	}
	stats("Recall", reads)
	stats("Context", pack)
	// Identical keys and vectors on two tables. The text differs by tenant.
	other, err := Open(ctx, "other", cfg.Embedder, WithDimensions(cfg.Dims), WithStore(b.store))
	require.NoError(t, err)
	var lag [2][]time.Duration
	filtered := 0
	omitted := 0
	for i, q := range queries[:50] {
		id := fmt.Sprintf("canary%d", i)
		for j, bank := range []*Bank{b, other} {
			m := Message{ID: id, At: time.Now().UTC(), Speaker: "probe", Text: fmt.Sprintf("tenant%d %d", j, i)}
			cache["probe: "+m.Text+"\n"] = cache[queryPrefix+q]
			err = bank.Record(ctx, "same-stream", []Message{m})
			start := time.Now()
			require.NoError(t, err)
			hits, err := bank.rank(ctx, q)
			duration := time.Since(start)
			require.NoError(t, err)
			require.True(t, slices.ContainsFunc(hits, func(h candidate) bool { return h.message.ID == id && h.message.Text == m.Text }))
			for _, h := range hits {
				if strings.HasPrefix(h.message.ID, "canary") {
					require.True(t, strings.HasPrefix(h.message.Text, fmt.Sprintf("tenant%d ", j)))
				}
			}
			text, err := bank.Context(ctx, q)
			require.NoError(t, err)
			if !strings.Contains(text, m.Text+"\n") {
				omitted++
			}
			require.NotContains(t, text, fmt.Sprintf("tenant%d ", 1-j))
			lag[j] = append(lag[j], duration)
			seen := false
			for ep, err := range bank.Recall(ctx, q) {
				if err != nil {
					t.Fatal(err)
				}
				if ep.ID == id {
					seen = true
				}
				if strings.HasPrefix(ep.ID, "canary") {
					require.True(t, strings.HasPrefix(ep.Text, fmt.Sprintf("tenant%d ", j)))
				}
			}
			if !seen {
				filtered++
			}
		}
	}
	stats("Record return to full rank, populated", lag[0])
	stats("Record return to full rank, new", lag[1])
	t.Logf("Recall filtered %d/100, Context omitted %d/100", filtered, omitted)
	for j, bank := range []*Bank{b, other} {
		for _, q := range queries[:50] {
			text, err := bank.Context(ctx, q)
			require.NoError(t, err)
			require.NotContains(t, text, fmt.Sprintf("tenant%d ", 1-j))
		}
	}
}

func TestXQuAD(t *testing.T) {
	ctx := t.Context()
	cfg, _, load, warm := auditVectors(t)
	type qa struct{ ID, Question string }
	type para struct {
		Context string
		QAs     []qa
	}
	langs := []string{"en", "zh", "ar", "ru"}
	banks := map[string]*Bank{}
	queries := map[string]map[string]string{}
	labels := map[string]string{}
	var chosen []string
	for _, lang := range langs {
		data, err := os.ReadFile(".locomo/xquad/xquad." + lang + ".json")
		require.NoError(t, err)
		var ds struct{ Data []struct{ Paragraphs []para } }
		require.NoError(t, json.Unmarshal(data, &ds))
		queries[lang] = map[string]string{}
		var ms []Message
		for _, article := range ds.Data {
			for _, p := range article.Paragraphs {
				id := strconv.Itoa(len(ms))
				ms = append(ms, Message{ID: id, Speaker: "A", At: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), Text: p.Context})

				for _, q := range p.QAs {
					if lang == "en" {
						labels[q.ID] = id
					} else {
						require.Equal(t, labels[q.ID], id)
					}
					queries[lang][q.ID] = q.Question
					load(queryPrefix + q.Question)
					if lang == "en" {
						chosen = append(chosen, q.ID)
					}
				}

			}
		}
		require.Len(t, ms, 240)
		require.Len(t, queries[lang], 1190)
		warm(ms)
		b := testBank(t, cfg)
		require.NoError(t, b.Record(ctx, "0", ms))
		banks[lang] = b
	}
	slices.Sort(chosen)
	require.Len(t, chosen, 1190)
	require.Len(t, labels, 1190)
	sum := 0
	for _, src := range langs {
		for _, dst := range langs {
			if src == dst {
				continue
			}
			hits := 0
			for _, id := range chosen {
				ranked, e := banks[dst].rank(ctx, queries[src][id])
				require.NoError(t, e)
				require.Len(t, ranked, 240)
				top := map[string]bool{}
				for _, h := range ranked[:10] {
					top[h.message.ID] = true
				}
				require.Len(t, top, 10)
				ok := top[labels[id]]
				if ok {
					hits++
				}
			}
			sum += hits
			t.Log(src, dst, hits)
		}
	}
	t.Logf("Recall@10 %d/14280 (%.2f%%)", sum, 100*float64(sum)/14280)
}
