package bench

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"os"
	"slices"
	"strings"
)

const baselinePath = ".locomo/bench/baseline.json"

var sampleSizes = map[string]int{"supportbench": sizes["supportbench"], "precision": sizes["precision"], "realtalk": 160, "locomo": 400, "longmemeval": 200, "beam1M": 140, "beam10M": 100}

func Baseline() (Scores, error) {
	r, err := ReadReport(baselinePath)
	if err != nil {
		return nil, fmt.Errorf("freeze a full reference with bench baseline FILE: %w", err)
	}
	scores := r.Scores()
	for ds := range r.Results {
		n := sampleSizes[ds]
		if n == 0 || len(scores[ds]) != n || len(r.Results[ds]) != n {
			return nil, fmt.Errorf("incomplete baseline for %s", ds)
		}
	}
	return scores, nil
}

// Freeze is explicit so a candidate can never change its own comparison set.
func (r Report) Freeze() error {
	if r.EvidenceTokens != 0 || r.EvidenceBytes != 0 && r.EvidenceBytes != DefaultEvidence {
		return fmt.Errorf("baseline requires the default evidence budget")
	}
	if !r.Full() || len(r.Results) != len(sizes) {
		return fmt.Errorf("expected a complete reference for every suite")
	}
	if _, err := r.Compare(nil); err != nil {
		return err
	}
	ref := Report{Results: map[string][]Result{}, Internal: true}
	for ds, n := range sampleSizes {
		rows, err := sample(ds, r.Results[ds], n)
		if err != nil {
			return err
		}
		ref.Results[ds] = rows
	}
	if err := os.MkdirAll(".locomo/bench", 0700); err != nil {
		return err
	}
	return ref.Save(baselinePath)
}

// Systematic sampling after stratification. Each interval has equal weight.
// Only the frozen reference contributes difficulty. BEAM histories are atomic
// to keep all abilities together and bound the cost of rebuilding the index.
func sample(ds string, rows []Result, n int) ([]Result, error) {
	type unit struct {
		kind  string
		score float64
		tie   string
		rows  []Result
	}
	width := 1
	if strings.HasPrefix(ds, "beam") {
		width = 20
	}
	units := map[string]*unit{}
	for _, r := range rows {
		key, kind := r.ID, r.Kind
		switch ds {
		case "locomo", "realtalk":
			if r.Category < 1 || r.Category > 5 {
				return nil, fmt.Errorf("invalid category for %s", r.ID)
			}
			conv, _, _ := strings.Cut(r.ID, "/")
			kind = fmt.Sprintf("%d/%s", r.Category, conv)
		case "longmemeval":
			if kind != "" && strings.Contains(r.ID, "_abs") {
				kind += "/abs"
			}
		case "supportbench", "precision":
			kind = ds
		case "beam1M", "beam10M":
			// BEAM splits general conversations into many small topics.
			if kind != "" && kind != "Math" && kind != "Coding" {
				kind = "General"
			}
			parts := strings.Split(r.ID, "/")
			if len(parts) != 4 {
				return nil, fmt.Errorf("invalid history %s", r.ID)
			}
			key = parts[0] + "/" + parts[1]
		}
		if kind == "" || r.Score < 0 || r.Score > 1 {
			return nil, fmt.Errorf("%s: missing stratum or invalid score for %s", ds, r.ID)
		}
		u := units[key]
		if u == nil {
			u = &unit{kind: kind, tie: fmt.Sprintf("%x", sha256.Sum256([]byte(key)))}
			units[key] = u
		}
		u.rows = append(u.rows, Result{ID: r.ID, Score: r.Score, Category: r.Category})
	}
	var ordered []*unit
	for _, u := range units {
		if len(u.rows) != width {
			return nil, fmt.Errorf("%s: incomplete sampling unit", ds)
		}
		slices.SortFunc(u.rows, func(a, b Result) int { return cmp.Compare(a.ID, b.ID) })
		for _, r := range u.rows {
			u.score += r.Score
		}
		ordered = append(ordered, u)
	}
	slices.SortFunc(ordered, func(a, b *unit) int {
		return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.score, b.score), cmp.Compare(a.tie, b.tie))
	})
	count := n / width
	var out []Result
	for i := 0; i < count; i++ {
		u := ordered[(2*i+1)*len(ordered)/(2*count)]
		out = append(out, u.rows...)
	}
	return out, nil
}
