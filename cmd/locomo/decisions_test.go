package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecision(t *testing.T) {
	for _, tc := range []struct {
		name, answers, want string
		check               bool
	}{
		{"route", `[{"name":"window","choice":"16"},{"name":"memory","choice":"sources"}]`, "sources-16kib", false},
		{"missing", `[{"name":"window","choice":"16"}]`, "", false},
		{"invalid", `[{"name":"window","choice":"4"},{"name":"memory","choice":"other"}]`, "", false},
		{"retry", `[{"name":"action","choice":"expand"}]`, "expand", true},
		{"accept", `[{"name":"action","choice":"keep"}]`, "keep", true},
		{"refused", `[{"name":"action","type":"refusal"}]`, "refusal", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var d decision
			require.NoError(t, json.Unmarshal([]byte(tc.answers), &d.Answers))
			got, err := d.selection(tc.check)
			if tc.want == "" {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}
