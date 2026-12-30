package main

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
)

// Only review when both complementary searches stay on the original topic.
func alignedSearches(query []float32, facets [][]float32) bool {
	return len(facets) == 2 && len(query) > 0 && slices.IndexFunc(facets, func(v []float32) bool {
		return len(v) != len(query) || !(cosine(query, v) >= .70)
	}) < 0
}

func speakerConflict(turns []retryTurn, question, answer string) bool {
	requested, mentioned := terms(question), terms(answer)
	var named, other bool
	for _, t := range turns {
		speaker := strings.ToLower(t.Speaker)
		if slices.Contains(requested, speaker) {
			named = true
		} else if slices.Contains(mentioned, speaker) {
			other = true
		}
		if named && other {
			return true
		}
	}
	return false
}

// Inputs contain only question embeddings and question-only search plans.
func loadRoute(prefix string, inputs []retryInput) error {
	raw, err := os.ReadFile(prefix + ".queries")
	if err != nil {
		return err
	}
	var queries map[string][]float32
	if err = json.Unmarshal(raw, &queries); err != nil {
		return err
	}
	raw, err = os.ReadFile(prefix + ".retry-facets.scores")
	if err != nil {
		return err
	}
	var plans []facetPlan
	if err = json.Unmarshal(raw, &plans); err != nil {
		return err
	}
	if len(inputs) != len(plans) {
		return errors.New("missing search plans")
	}
	for i, x := range inputs {
		p := plans[i]
		q := queries[x.ID]
		if p.Question != x.Q.Question || len(q) != 512 || len(p.Queries) != len(p.Vectors) || slices.ContainsFunc(p.Vectors, func(v []float32) bool { return len(v) != len(q) }) {
			return errors.New("misaligned search inputs")
		}
		if !alignedSearches(q, p.Vectors) {
			inputs[i].Fusion = ""
		}
	}
	return nil
}
