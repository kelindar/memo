package bench

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

type Summary struct {
	Name          string
	Count         int
	Score, Before float64
	Gains, Losses []string
}

func ReadReport(path string) (Report, error) {
	var r Report
	if err := readJSON(path, &r); err != nil {
		return r, err
	}
	if len(r.Results) == 0 {
		return r, fmt.Errorf("%s has no results", path)
	}
	return r, nil
}

func (r Report) Save(path string) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(path+".tmp", data, 0600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func (r Report) Scores() Scores {
	scores := Scores{}
	for ds, rows := range r.Results {
		scores[ds] = map[string]float64{}
		for _, row := range rows {
			scores[ds][row.ID] = row.Score
		}
	}
	return scores
}

// Compare only identical samples. LoCoMo standard is a subset of the same rows.
func (r Report) Compare(base Scores) ([]Summary, error) {
	var summaries []Summary
	for ds, rows := range r.Results {
		before := base[ds]
		if len(rows) == 0 || base != nil && len(before) != len(rows) {
			return nil, fmt.Errorf("%s: sample size changed", ds)
		}
		total := Summary{Name: ds}
		standard := Summary{Name: "standard"}
		seen := map[string]bool{}
		for _, row := range rows {
			old, ok := before[row.ID]
			if seen[row.ID] || row.ID == "" || base != nil && !ok {
				return nil, fmt.Errorf("%s: invalid sample ID %q", ds, row.ID)
			}
			seen[row.ID] = true
			if base == nil {
				old = row.Score
			}
			total.add(row, old)
			if ds == "locomo" && row.Category != 5 {
				standard.add(row, old)
			}
		}
		summaries = append(summaries, total)
		if standard.Count > 0 {
			summaries = append(summaries, standard)
		}
	}
	sort.Slice(summaries, func(i, j int) bool { return summaries[i].Name < summaries[j].Name })
	for i, s := range summaries {
		summaries[i].Score /= float64(s.Count)
		summaries[i].Before /= float64(s.Count)
	}
	return summaries, nil
}

func (s *Summary) add(row Result, old float64) {
	s.Count++
	s.Score += row.Score
	s.Before += old
	if row.Score > old {
		s.Gains = append(s.Gains, row.ID)
	}
	if row.Score < old {
		s.Losses = append(s.Losses, row.ID)
	}
}

func CacheInfo() (string, error) {
	var b strings.Builder
	for _, path := range []string{".locomo/responses.sqlite", ".locomo/bench/ranks.sqlite"} {
		info, err := os.Stat(path)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%s  %.1f MiB\n", path, float64(info.Size())/(1<<20))
	}
	return b.String(), nil
}
func (r Report) Full() bool {
	if r.Internal || len(r.Results) == 0 {
		return false
	}
	for ds, rows := range r.Results {
		if sizes[ds] == 0 || len(rows) != sizes[ds] {
			return false
		}
	}
	return true
}
