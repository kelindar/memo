package bench

import (
	"crypto/sha256"
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/require"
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
