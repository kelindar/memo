package main

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWideMessages(t *testing.T) {
	for _, width := range []int{1024, 2048, 4096} {
		name := fmt.Sprintf("raw-next-unit-q4-m%d", width)
		t.Run(name, func(t *testing.T) {
			a, b := make([]float32, width), make([]float32, width)
			a[0], b[0] = 1, 1
			a[width-1], b[width-1] = 1, -3
			wide := encodeSpans([]sentenceVector{quantizeWidth(a), quantizeWidth(b)}, name)
			control := encodeSpans([]sentenceVector{quantize(a), quantize(b)}, "raw-next-unit-q4-512")
			require.Len(t, wide, 1)
			require.Len(t, control, 1)
			assert.Equal(t, control[0].q4.Bytes(), wide[0].q4.Bytes())
			parent := chunkParent(wide)
			require.Len(t, parent, width)
			assert.Negative(t, parent[width-1])
			assert.Equal(t, 10, trialBatches(name))
		})
	}
}

func TestPackedChunks(t *testing.T) {
	var input, query [512]float32
	input[0], input[256] = 1, 1
	query[0], query[256] = 1, -1
	src := []sentenceVector{quantize(input[:]), quantize(input[:])}
	parent := chunkParent(partitionSpans(src))
	for _, tc := range []struct {
		variant string
		bytes   int
		score   float64
	}{
		{"q4-256", 144, 1},
		{"q8-256", 272, 1},
		{"q4-512", 288, 0},
		{"q8-512", 544, 0},
	} {
		t.Run(tc.variant, func(t *testing.T) {
			name := "raw-next-unit-" + tc.variant
			chunks := encodeSpans(src, name)
			require.Len(t, chunks, 1)
			assert.Equal(t, parent, chunkParent(chunks))
			v := chunks[0]
			assert.Equal(t, tc.bytes, len(v.q4.Bytes())+len(v.q8.Bytes()))
			v.values, v.peaks = nil, nil
			assert.InDelta(t, tc.score, v.similarity(query[:]), 1e-5)
			assert.Equal(t, 10, trialBatches(name))
		})
	}
}

func TestSpanChunks(t *testing.T) {
	makeVector := func(text string, x, y, z float32) sentenceVector {
		var values [512]float32
		values[0], values[1], values[2] = x, y, z
		v := quantize(values[:])
		v.text = text
		return v
	}
	t.Run("prefer later pair", func(t *testing.T) {
		vs := []sentenceVector{makeVector("a", 1, 0, 0), makeVector("b", .72, .69, 0), makeVector("c", .4, .92, 0)}
		chunks := partitionSpans(vs)
		require.Len(t, chunks, 2)
		assert.Equal(t, "a", chunks[0].text)
		assert.Equal(t, "b c", chunks[1].text)
	})
	t.Run("query selects boundaries", func(t *testing.T) {
		vs := []sentenceVector{makeVector("a", 1, 0, 0), makeVector("b", 0, 1, 0), makeVector("c", 0, 0, 1), makeVector("d", 1, 0, 0)}
		var q [512]float32
		q[1], q[2] = 1, 1
		score, excerpt := bestWindow(vs, q[:])
		assert.InDelta(t, 1, score, 1e-6)
		assert.Equal(t, "b c", excerpt)
		q[0], q[1] = 1, 0
		_, excerpt = bestWindow(vs, q[:])
		assert.Equal(t, "c d", excerpt)
	})
	t.Run("bounded spans", func(t *testing.T) {
		a := makeVector("a", 1, 0, 0)
		got := partitionSpans([]sentenceVector{a, a, a, a})
		require.Len(t, got, 2)
		assert.Equal(t, "a a a a", spanText(got))
	})
	t.Run("selective topic change", func(t *testing.T) {
		a, b := makeVector("a", 1, 0, 0), makeVector("b", 0, 1, 0)
		assert.False(t, topicChange([]sentenceVector{a, b}))
		assert.False(t, topicChange([]sentenceVector{a, a, a}))
		assert.True(t, topicChange([]sentenceVector{a, a, b}))
	})
	t.Run("equal chunk weights", func(t *testing.T) {
		a, b := makeVector("a", 3, 0, 0), makeVector("b", 0, 1, 0)
		parent := chunkParent([]sentenceVector{a, b})
		require.Len(t, parent, 512)
		assert.InDelta(t, 0.70710678, parent[0], 1e-6)
		assert.Equal(t, parent[0], parent[1])
	})
	t.Run("compact similarity", func(t *testing.T) {
		v := makeVector("a", 1, 0, 0)
		v.values = v.values[:256]
		v.peaks = v.peaks[:1]
		var q [512]float32
		q[0], q[256] = 1, 10
		assert.InDelta(t, 1, v.similarity(q[:]), 1e-6)
	})
}
