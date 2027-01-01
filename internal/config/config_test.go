package config

import (
	"testing"
	"unicode/utf8"

	"github.com/kelindar/table"
	"github.com/stretchr/testify/assert"
)

func TestRead(t *testing.T) {
	defaults := Options{Store: new(table.Store), Limit: 64, Count: utf8.RuneCountInString}
	q := defaults.Read()
	assert.Nil(t, q.Store)
	assert.Equal(t, 64, q.Limit)
	assert.Equal(t, 1, q.Count("猫"))
}
