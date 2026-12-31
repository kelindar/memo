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
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tiktoken-go/tokenizer"
	_ "modernc.org/sqlite"
)

// Exercise the library with a read-only cache. No provider or labels are available.
func TestDevRetrieval(t *testing.T) {
	const dir = ".locomo/bench/"
	fixture := os.Getenv("MEMO_FIXTURE")
	if fixture == "" {
		fixture = "dev"
	}
	require.Contains(t, []string{"dev", "xquad", "cross", "support", "unified", "expanded", "mixed", "beam1M", "beam10M"}, fixture)
	base := dir + fixture
	smoke := os.Getenv("MEMO_SMOKE") == "1"
	capture := os.Getenv("MEMO_CANDIDATES") == "1"
	if smoke {
		base = dir + "smoke/" + fixture
	} else if os.Getenv("MEMO_FULL") == "1" {
		require.FileExists(t, dir+"full/ids.json")
		base = dir + "full/" + fixture
	}
	cache, err := sql.Open("sqlite", "file:"+dir+"ranks.sqlite?_pragma=busy_timeout(30000)&_pragma=journal_mode(WAL)")
	require.NoError(t, err)
	defer cache.Close()
	_, err = cache.Exec("CREATE TABLE IF NOT EXISTS rankings (key BLOB PRIMARY KEY, value BLOB NOT NULL) WITHOUT ROWID")
	require.NoError(t, err)
	version := retrievalRevision(t)
	useEvidence := smoke || fixture == "mixed" || os.Getenv("MEMO_EVIDENCE") == "1"
	var count func(string) int
	if useEvidence {
		version = append(version, 2)
		if fixture == "mixed" {
			enc, err := tokenizer.Get(tokenizer.O200kBase)
			require.NoError(t, err)
			count = func(s string) int {
				n, err := enc.Count(s)
				require.NoError(t, err)
				return n
			}
		}
	}
	if capture {
		version = append(version, 1)
	}
	db, err := sql.Open("sqlite", "file:.locomo/responses.sqlite?mode=ro&_pragma=busy_timeout(30000)&_pragma=cache_size(-262144)")
	require.NoError(t, err)
	defer db.Close()
	f, err := os.Open(base + ".jsonl")
	require.NoError(t, err)
	defer f.Close()
	decoder := json.NewDecoder(f)
	missing := map[string]bool{}
	type trace struct {
		Top, Packed, Ranked []string
		ChunkScores         []float64
		Packet              string
		Bytes               int
		Raw                 []string          `json:",omitempty"`
		Excerpts            map[string]string `json:",omitempty"`
		Windows             map[int]string    `json:",omitempty"`
	}
	results := map[string]trace{}
	var mu sync.Mutex
	t.Run("banks", func(t *testing.T) {
		for n := 0; ; n++ {
			var bank struct {
				Windows  []int
				Messages [][]Message
				Queries  map[string]string
				Rewrites map[string][]string
				Prefix   map[string]string
			}
			if err := decoder.Decode(&bank); err == io.EOF {
				break
			} else {
				require.NoError(t, err)
			}
			t.Run(strconv.Itoa(n), func(t *testing.T) {
				if (smoke && count == nil) || (fixture == "dev" && os.Getenv("MEMO_FULL") == "1") {
					t.Parallel()
				}
				local := map[string]trace{}
				absent := map[string]bool{}
				defer func() {
					mu.Lock()
					defer mu.Unlock()
					for k, v := range local {
						require.NotContains(t, results, k)
						results[k] = v
					}
					for k := range absent {
						missing[k] = true
					}
				}()
				h := sha256.New()
				h.Write(version)
				if useEvidence {
					require.NoError(t, json.NewEncoder(h).Encode([]any{fixture, bank.Rewrites, bank.Prefix}))
				}
				if len(bank.Windows) > 0 {
					require.NoError(t, json.NewEncoder(h).Encode(bank.Windows))
				}
				require.NoError(t, json.NewEncoder(h).Encode(bank.Messages))
				prefix := h.Sum(nil)
				keys := map[string][32]byte{}
				for id, q := range bank.Queries {
					hash := sha256.Sum256(append(prefix[:len(prefix):len(prefix)], q...))
					keys[id] = hash
					var data []byte
					if err := cache.QueryRow("SELECT value FROM rankings WHERE key=?", hash[:]).Scan(&data); err != sql.ErrNoRows {
						require.NoError(t, err)
						var r trace
						require.NoError(t, json.Unmarshal(data, &r))
						local[id] = r
						delete(bank.Queries, id)
					}
				}
				if len(bank.Queries) == 0 {
					return
				}
				// Release the snapshot between histories so concurrent cache fills can checkpoint.
				tx, err := db.BeginTx(t.Context(), nil)
				require.NoError(t, err)
				stmt, err := tx.Prepare("SELECT value FROM vectors WHERE key=?")
				require.NoError(t, err)
				vectors := map[string][]float32{}
				load := func(s string) {
					if vectors[s] != nil || absent[s] {
						return
					}
					key := sha256.Sum256([]byte("qwen/qwen3-embedding-8b/512/" + s))
					var blob []byte
					if err := stmt.QueryRow(key[:]).Scan(&blob); err == sql.ErrNoRows {
						absent[s] = true
						return
					} else {
						require.NoError(t, err)
					}
					require.Len(t, blob, 2048)
					v := make([]float32, 512)
					require.NoError(t, binary.Read(bytes.NewReader(blob), binary.LittleEndian, v))
					vectors[s] = v
				}
				for _, ms := range bank.Messages {
					for _, m := range ms {
						for _, s := range sentences(m.Text) {
							load(m.Speaker + ": " + s + "\n")
						}
					}
				}
				for _, q := range bank.Queries {
					load(queryPrefix + q)
				}
				for id := range bank.Queries {
					for _, q := range bank.Rewrites[id] {
						load(queryPrefix + q)
					}
				}
				require.NoError(t, tx.Rollback())
				if len(absent) > 0 {
					return
				}
				embed := EmbedBatchFunc(func(_ context.Context, texts []string) ([][]float32, error) {
					out := make([][]float32, len(texts))
					for i, s := range texts {
						out[i] = vectors[s]
						if out[i] == nil {
							return nil, fmt.Errorf("unprepared input")
						}
					}
					return out, nil
				})
				b := testBank(t, Config{Dims: 512, Embedder: embed})
				for j, ms := range bank.Messages {
					require.NoError(t, b.Record(t.Context(), strconv.Itoa(j), ms))
				}
				for id, q := range bank.Queries {
					if useEvidence {
						limit := 8192
						if count != nil {
							limit = 7988 - count(bank.Prefix[id])
						}
						packet, err := b.Evidence(t.Context(), q, limit, count, bank.Rewrites[id]...)
						require.NoError(t, err)
						packet = bank.Prefix[id] + packet
						r := trace{Packet: packet, Bytes: len(packet)}
						payload, err := json.Marshal(r)
						require.NoError(t, err)
						hash := keys[id]
						_, err = cache.Exec("INSERT OR IGNORE INTO rankings VALUES(?,?)", hash[:], payload)
						require.NoError(t, err)
						local[id] = r
						continue
					}
					hits, err := b.rank(t.Context(), q)
					require.NoError(t, err)
					var r trace
					for _, h := range hits[:min(len(hits), 10)] {
						r.Top = append(r.Top, h.message.ID)
					}
					if capture {
						r.Excerpts = make(map[string]string)
						for _, h := range hits[:min(512, len(hits))] {
							r.Raw = append(r.Raw, h.message.ID)
							r.Excerpts[h.message.ID] = h.excerpt()
						}
					}
					balance(hits, 8192)
					depth := 256
					if capture {
						depth = 512
					}
					for _, h := range hits[:min(depth, len(hits))] {
						if capture {
							r.Excerpts[h.message.ID] = h.excerpt()
						}
						r.Ranked = append(r.Ranked, h.message.ID)
						r.ChunkScores = append(r.ChunkScores, h.chunkScore)
					}
					ms := selectMessages(hits, terms(q), 8192)
					r.Packet = renderMessages(ms)
					r.Bytes = len(r.Packet)
					require.LessOrEqual(t, r.Bytes, 8192)
					for _, m := range ms {
						r.Packed = append(r.Packed, m.ID)
					}
					if !capture && len(bank.Windows) > 0 {
						r.Windows = make(map[int]string)
						for _, limit := range bank.Windows {
							packet, err := b.Context(t.Context(), q, limit)
							require.NoError(t, err)
							require.LessOrEqual(t, len(packet), limit)
							r.Windows[limit] = packet
						}
					}
					hash := keys[id]
					payload, err := json.Marshal(r)
					require.NoError(t, err)
					_, err = cache.Exec("INSERT OR IGNORE INTO rankings VALUES(?,?)", hash[:], payload)
					require.NoError(t, err)
					local[id] = r
				}
			})
		}
	})
	if useEvidence {
		base += "-evidence"
	} else if capture {
		base += "-candidates"
	} else if os.Getenv("MEMO_COMPARE") == "1" {
		base += "-baseline"
	}
	var texts []string
	for k := range missing {
		texts = append(texts, k)
	}
	slices.Sort(texts)
	data, err := json.Marshal(texts)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(base+"-missing.vec", data, 0600))
	require.Zero(t, len(missing), "missing cached inputs (see fixture missing vector list)")
	if t.Failed() {
		return
	}
	require.NotEmpty(t, results)
	data, err = json.Marshal(results)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(base+"-traces.json", data, 0600))
}

// Any change to the retrieval implementation or its dependencies invalidates results.
func retrievalRevision(t *testing.T) []byte {
	t.Helper()
	h := sha256.New()
	for _, pattern := range []string{"go.mod", "*.go", "internal/segment/*.go"} {
		paths, err := filepath.Glob(pattern)
		require.NoError(t, err)
		require.NotEmpty(t, paths)
		for _, path := range paths {
			if strings.HasSuffix(path, "_test.go") && path != "dev_retrieval_test.go" {
				continue
			}
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			fmt.Fprintf(h, "%s:%x\n", path, sha256.Sum256(data))
		}
	}
	return h.Sum(nil)
}
