package bench

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"strconv"
	"testing"
	"time"

	"github.com/kelindar/memo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tiktoken-go/tokenizer"
)

func TestVectorCache(t *testing.T) {
	m := testModels(t, 0)
	_, err := m.db.Exec("CREATE TABLE vectors(key BLOB PRIMARY KEY,value BLOB NOT NULL)")
	require.NoError(t, err)
	key := sha256.Sum256([]byte("qwen/qwen3-embedding-8b/512/hello"))
	v := make([]float32, 512)
	v[1] = 0.25
	data, err := binary.Append(nil, binary.LittleEndian, v)
	require.NoError(t, err)
	_, err = m.db.Exec("INSERT INTO vectors VALUES(?,?)", key[:], data)
	require.NoError(t, err)
	out, err := m.vectors(t.Context(), []string{"hello", "hello"})
	require.NoError(t, err)
	require.Equal(t, [][]float32{v, v}, out)
	_, err = m.vectors(t.Context(), []string{"missing"})
	require.ErrorContains(t, err, "offline")
	calls, _ := m.usage()
	require.Zero(t, calls)
}

func TestPacketLimit(t *testing.T) {
	t.Chdir(t.TempDir())
	db, err := openRanks()
	require.NoError(t, err)
	defer db.Close()
	h := History{Cases: []Case{{Question: "Where?"}}}
	var turns []memo.Message
	for i := range 30 {
		turns = append(turns, memo.Message{ID: strconv.Itoa(i), At: time.Unix(int64(i+1), 0), Speaker: "Ana", Text: "I visited Paris with my friends on holiday. " + strconv.Itoa(i)})
	}
	h.Messages = [][]memo.Message{turns}
	embed := func(_ context.Context, texts []string) ([][]float32, error) {
		v := make([][]float32, len(texts))
		for i := range v {
			v[i] = make([]float32, 512)
			v[i][0] = 1
		}
		return v, nil
	}
	r := retrieval{ranks: db, embed: embed, limit: DefaultEvidence}
	large, err := r.packets(t.Context(), h)
	require.NoError(t, err)
	require.Len(t, large, 1)
	assert.Greater(t, len(large[0].Text), 256)
	r.limit = 256
	small, err := r.packets(t.Context(), h)
	require.NoError(t, err)
	require.Len(t, small, 1)
	assert.LessOrEqual(t, len(small[0].Text), 256)
	r.tokens = 80
	r.limit = DefaultEvidence
	enc, err := tokenizer.Get(tokenizer.O200kBase)
	require.NoError(t, err)
	for _, control := range []bool{true, false} {
		r.control = control
		packets, err := r.packets(t.Context(), h)
		require.NoError(t, err)
		n, err := enc.Count(packets[0].Text)
		require.NoError(t, err)
		require.Positive(t, n)
		require.LessOrEqual(t, n, r.tokens)
		require.Equal(t, !control, packets[0].Documents)
	}
	r.tokens = 0
	r.embed = nil
	r.limit = DefaultEvidence
	again, err := r.packets(t.Context(), h)
	require.NoError(t, err)
	assert.Equal(t, large, again)
}
