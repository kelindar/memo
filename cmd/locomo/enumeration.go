package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
)

var aggregateExamples = []string{
	"How many distinct activities did I participate in altogether?",
	"How much money did I spend in total?",
	"How often did they visit those places?",
	"How many more days passed between the two events?",
	"What is the difference between the two amounts?",
	"What items have they collected over time?",
	"List all the examples of things we did together.",
	"Which books or movies did this person mention?",
	"¿Cuántos tipos diferentes de cosas he comprado?",
	"この人がこれまでに取り組んだ趣味をすべて挙げてください。",
}
var directExamples = []string{
	"What is the name of the person?",
	"When did it happen?",
	"Where did they go that day?",
	"What does this person do for work?",
	"What might they prefer and why?",
	"Can you recommend something based on what you know about me?",
	"What did I tell you previously?",
	"What is the latest update?",
	"¿De qué hablaron en esa conversación?",
	"そのとき何をしていましたか？",
}

func (r *router) enumeration(ctx context.Context, prefix string, inputs []retryInput) error {
	data, err := os.ReadFile(prefix + ".queries")
	if err != nil {
		return err
	}
	var q map[string][]float32
	if err = json.Unmarshal(data, &q); err != nil {
		return err
	}
	var phrases []string
	for _, group := range [][]string{aggregateExamples, directExamples} {
		for _, s := range group {
			phrases = append(phrases, instruction+s)
		}
	}
	r.key = credential("OPENROUTER")
	vectors, err := r.qwenBatch(ctx, phrases, 512)
	if err != nil {
		return err
	}
	for i, x := range inputs {
		v := q[x.ID]
		if len(v) != 512 {
			return errors.New("invalid query embedding")
		}
		inputs[i].Enumerate = nearestGroup(v, vectors, len(aggregateExamples))
	}
	return nil
}
func nearestGroup(v []float32, vectors [][]float32, limit int) bool {
	selected := false
	best := -2.
	for j, u := range vectors {
		if score := cosine(v, u); score > best {
			best = score
			selected = j < limit
		}
	}
	return selected
}

const countPrompt = `Audit the draft's completeness using the dated records as evidence. Identify the requested set, time bounds and unit. In notes make a compact ledger of each qualifying item, including incidental facts across all dates. Check each owner, actual versus planned events, quantities, updates and duplicates. Include items in all requested subcategories. Use explicit stated totals over incomplete examples. Work out arithmetic and comparisons from the ledger. Retain correct draft details unless contradicted. Give a direct result and all relevant examples with names. For an approximate value lead with the numeric estimate. Do not invent items. Use the question's language. Return JSON only {"notes":["..."],"answer":"complete result"}.
`
