package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVectorCache(t *testing.T) {
	t.Chdir(t.TempDir())
	db, err := openResponses()
	require.NoError(t, err)
	responses = db
	t.Cleanup(func() { responses = nil; require.NoError(t, db.Close()) })
	r := &router{}
	texts := []string{"hello", "世界"}
	params := map[string]any{"model": qwen, "input": texts, "encoding_format": "float", "dimensions": 512}
	data, err := json.Marshal(params)
	require.NoError(t, err)
	path := fmt.Sprintf(".locomo/%x.f32", sha256.Sum256(data))
	var buf bytes.Buffer
	for i := range texts {
		v := make([]float32, 512)
		v[i] = 1
		require.NoError(t, binary.Write(&buf, binary.LittleEndian, v))
	}
	require.NoError(t, os.WriteFile(path, buf.Bytes(), 0600))
	_, err = r.benchVectors(t.Context(), texts)
	require.NoError(t, err)
	require.NoError(t, os.Remove(path))
	got, err := r.benchVectors(t.Context(), []string{"世界", "hello", "世界"})
	require.NoError(t, err)
	require.Equal(t, float32(1), got["世界"][1])
	require.Equal(t, float32(1), got["hello"][0])
	_, err = r.benchVectors(t.Context(), []string{"missing"})
	require.Error(t, err)
	require.Zero(t, r.charged)
}
