package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUnknownCustomer(t *testing.T) {
	_, err := new(router).supportAnswer(t.Context(), "", "", supportQuery{}, nil, nil)
	assert.ErrorContains(t, err, "no customer bank")
}

func TestDocumentSearch(t *testing.T) {
	docs := []passageDoc{{"a", "あいう"}, {"b", "جديد"}, {"c", "école"}}
	vectors := map[string][]float32{"あいう": {0, 1}, "جديد": {1, 0}, "école": {0, 1}, instruction + "جديد": {1, 0}}
	index := indexDocs(docs, vectors)
	want := "b: جديد\n"
	assert.Equal(t, want, index.search([]string{"جديد"}, vectors, len(want)))
	assert.NotContains(t, index.search([]string{"جديد"}, vectors, len(want)-1), "جديد")
	assert.Empty(t, index.search([]string{"جديد"}, vectors, 1))
	scores := []float64{1, 1, 1}
	standardize(scores)
	assert.Equal(t, []float64{0, 0, 0}, scores)
}
