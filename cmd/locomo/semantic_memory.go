package main

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/kelindar/memo"
	"github.com/kelindar/table"
)

func normalized(v []float32) []float32 {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	out := make([]float32, len(v))
	if sum > 0 {
		scale := float32(1 / math.Sqrt(sum))
		for i, x := range v {
			out[i] = x * scale
		}
	}
	return out
}

// Pool normalized messages without modifying the embedding cache. Local
// thresholds use only earlier boundaries from the current session.
func semanticGroups(turns []passage, vectors [][]float32, variant string) ([][]memo.Message, [][]float32) {
	var groups [][]memo.Message
	var centers [][]float32
	var sum, prev []float32
	var recent []float64
	for i, t := range turns {
		cur := normalized(vectors[i][:512])
		join := false
		if i == 0 || t.msg.At.Sub(turns[i-1].msg.At) != time.Nanosecond {
			recent = nil
		} else {
			threshold := 0.65
			score := cosine(prev, cur)
			switch variant {
			case "raw-next-unit-centroid", "raw-next-unit-retain":
				score = cosine(sum, cur)
			case "raw-next-unit-adaptive":
				if len(recent) > 0 {
					threshold = 0
					for _, s := range recent {
						threshold += s
					}
					threshold /= float64(len(recent))
				}
				recent = append(recent, score)
				if len(recent) > 4 {
					recent = recent[1:]
				}
			}
			join = len(groups[len(groups)-1]) < 6 && score >= threshold
		}
		if !join {
			if sum != nil {
				centers = append(centers, normalized(sum))
			}
			groups = append(groups, nil)
			sum = make([]float32, 512)
		}
		for j, x := range cur {
			sum[j] += x
		}
		n := len(groups) - 1
		groups[n] = append(groups[n], t.msg)
		prev = cur
	}
	if sum != nil {
		centers = append(centers, normalized(sum))
	}
	return groups, centers
}

func (r *router) semanticUnits(ctx context.Context, store *table.Store, name, id string, turns []passage, variant string) (*unitIndex, error) {
	inputs := make([]string, len(turns))
	for i, t := range turns {
		inputs[i] = t.msg.Speaker + ": " + t.msg.Text
	}
	vectors, err := r.semantic(nil)(ctx, inputs)
	if err != nil {
		return nil, err
	}
	var groups [][]memo.Message
	var centers [][]float32
	if variant == "raw-next-unit-message" || variant == "raw-next-unit-late" {
		for i, t := range turns {
			groups = append(groups, []memo.Message{t.msg})
			centers = append(centers, normalized(vectors[i][:512]))
		}
	} else {
		groups, centers = semanticGroups(turns, vectors, variant)
	}
	u := &unitIndex{groups: map[time.Time][]memo.Message{}, width: 512}
	if variant == "raw-next-unit-retain" {
		u.sentences = sentenceIndex{}
		for i, t := range turns {
			u.sentences[t.msg.At] = []sentenceVector{quantize(vectors[i])}
		}
	}
	entries := make([]memoryEpisode, len(groups))
	texts := make([]string, len(groups))
	size := 0
	for i, g := range groups {
		entries[i].at = g[0].At
		u.groups[g[0].At] = g
		texts[i] = unitText(g, nil)
		size += len(texts[i])
	}
	u.rows, err = writeSized(ctx, store, name, entries, texts, centers, u.width)
	if err != nil {
		return nil, err
	}
	fmt.Printf("%s units=%d text=%d primary=%d width=%d secondary=%d inputs=%d\n", id, len(groups), size, len(centers), u.width, len(u.sentences), len(inputs))
	return u, nil
}
