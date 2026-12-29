package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/kelindar/memo"
	"github.com/stretchr/testify/assert"
)

func TestPromoteNeighbors(t *testing.T) {
	hits := make([]candidate, 12)
	for i, ns := range []int{2, 20, 30, 40, 50, 60, 70, 80, 10, 1, 3, 4} {
		hits[i].message.At = time.Unix(0, int64(ns))
	}
	promoteNeighbors(hits)
	var order []int
	for _, h := range hits {
		order = append(order, h.message.At.Nanosecond())
	}
	assert.Equal(t, []int{2, 20, 30, 40, 50, 60, 70, 80, 1, 3, 10, 4}, order)
}

func TestFuseChunks(t *testing.T) {
	var hits []candidate
	var vectors [][]float32
	for i := range 17 {
		hits = append(hits, candidate{message: memo.Message{Text: fmt.Sprint(i), At: time.Unix(1, int64(i))}})
		vectors = append(vectors, []float32{1, 0})
	}
	for i := 13; i < 17; i++ {
		hits[i].message.At = time.Unix(2, int64(i))
	}
	hits[13].message.Text = "0"
	vectors[14] = []float32{0, 1}
	vectors[16] = []float32{1, 0}
	fuseChunks(hits, vectors[:16])
	assert.Equal(t, "0", hits[0].message.Text)
	assert.Equal(t, "15", hits[1].message.Text)
	assert.Equal(t, "16", hits[16].message.Text)
	var got []string
	for _, h := range hits {
		got = append(got, h.message.Text)
	}
	assert.ElementsMatch(t, []string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "0", "14", "15", "16"}, got)
}
