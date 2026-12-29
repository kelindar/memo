package main

import (
	"strings"
	"testing"

	"github.com/kelindar/memo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRelationGroups(t *testing.T) {
	facts := []trialDoc{
		{sources: []memo.Message{{ID: "a", Speaker: "Alex"}}},
		{sources: []memo.Message{{ID: "b", Speaker: "Alex"}}},
	}
	docs, err := parseRelations(`{"visited cities":{"2":"Lima","1":"Oslo","9":"bad"},"bad ids":{"0":"missing"},"likes":{"1":"snow"}}`, facts)
	require.NoError(t, err)
	require.Len(t, docs, 2)
	assert.Equal(t, "Alex likes: snow", docs[0].text)
	assert.Equal(t, "Alex visited cities: Oslo; Lima", docs[1].text)
	assert.Equal(t, []memo.Message{facts[0].sources[0], facts[1].sources[0]}, docs[1].sources)
	_, err = parseRelations("not JSON", facts)
	assert.Error(t, err)
}

func TestRelationBudget(t *testing.T) {
	full := strings.Repeat("日", 511) + "ab"
	assert.Equal(t, full+"\n", relationPrefix([]string{full, "more"}))
	assert.Equal(t, "short\n", relationPrefix([]string{full + "x", "short"}))
	assert.True(t, collectionQuery(terms("How many times did Alex travel?")))
	assert.True(t, collectionQuery(terms("Which cities did Alex visit?")))
	assert.False(t, collectionQuery(terms("How did Alex get there?")))
	assert.False(t, collectionQuery(nil))
}
