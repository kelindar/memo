package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEmbeddings(t *testing.T) {
	var e embeddings
	require.NoError(t, json.Unmarshal([]byte(`{"model":"Qwen/Qwen3-Embedding-8B","data":[{"index":1},{"index":0}]}`), &e))
	for i := range e.Data {
		e.Data[i].Embedding = make([]float32, dims)
		e.Data[i].Embedding[0] = float32(i + 1)
	}
	vectors, err := e.ordered(2)
	require.NoError(t, err)
	assert.Equal(t, float32(2), vectors[0][0])
	assert.Equal(t, float32(1), vectors[1][0])
	_, err = e.ordered(3)
	assert.Error(t, err)
	e.Model = "other"
	_, err = e.ordered(2)
	assert.Error(t, err)
	e.Model = qwen
	e.Data[0].Index = 0
	_, err = e.ordered(2)
	assert.Error(t, err)
	e.Data[0].Index = 1
	e.Data[0].Embedding[0] = 0
	_, err = e.ordered(2)
	assert.Error(t, err)
	e.Data[0].Embedding = []float32{1}
	_, err = e.ordered(2)
	assert.Error(t, err)
}
