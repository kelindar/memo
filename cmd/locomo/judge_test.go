package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJudge(t *testing.T) {
	t.Chdir(t.TempDir())
	q := question{Question: "When?", Answer: "Tuesday"}
	prompt := rubric + `{"candidates":["Tuesday"],"question":"When?","reference":"Tuesday"}`
	cached(t, prompt, `{"correct":[true]}`)
	results, err := new(router).grade(t.Context(), q, []string{"Tuesday", "Tuesday"})
	require.NoError(t, err)
	assert.Equal(t, []bool{true, true}, results)
	retry := rubric + `{"candidates":["Monday"],"question":"When?","reference":"Tuesday"}` + "\nReturn exactly 1 boolean values."
	cached(t, retry, `{"correct":[false]}`)
	results, err = new(router).grade(t.Context(), q, []string{"Monday"})
	require.NoError(t, err)
	assert.Equal(t, []bool{false}, results)
	q.Answer = nil
	_, err = new(router).grade(t.Context(), q, []string{"Tuesday"})
	assert.Error(t, err)
}
