package bench

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kelindar/memo"
)

// Universal profile from PrecisionMemBench src/retrieval.external.eval.test.ts.
const precisionPersona = "You prefer direct answers without preamble. You push back when plans have problems rather than defaulting to agreement. You edit AI output; you do not let AI edit your prose."

type belief struct {
	ID                  string `json:"_id"`
	User                string `json:"user_id"`
	Resolved            string `json:"resolved_at"`
	Superseded          string `json:"superseded_by"`
	Type, Content       string
	Scope, Participants []string
	Pinned              bool
}

type beliefRule struct {
	MustInclude, ShouldInclude, MustExclude, ShouldOnlyInclude []string
	MinCount                                                   int
	MaxCount                                                   *int
	OrderedBefore                                              [][2]string
}

type precisionCase struct {
	CaseID, Query, UserID string
	Scope                 []string
	Budget                struct{ MaxBeliefs, MaxQuestions *int }
	Expect                struct {
		PinnedFacts, OpenQuestions, RelevantBeliefs beliefRule
		PersonaPrelude                              struct {
			NonEmpty, IsNull         bool
			Contains, MustNotContain []string
		}
		NoiseCheck struct{ MustNotSurface []string }
	}
	TurnIndex          int
	UserMessage        string
	CreateBeliefAtTurn *belief
}

func precision(ctx context.Context, embed memo.EmbedBatchFunc, selected map[string]float64) ([]Result, error) {
	const root = ".locomo/pmb"
	const revision = "61a712a1754e7d27b6dee42da32a2c214b003ece"
	if err := checkRevision(root, revision, "fixtures"); err != nil {
		return nil, err
	}
	var seed []belief
	var cases []precisionCase
	var sessions []struct {
		CaseID string
		Turns  []precisionCase
	}
	if err := readJSON(root+"/fixtures/beliefs.seed.json", &seed); err != nil {
		return nil, err
	}
	if err := readJSON(root+"/fixtures/retrieval.cases.json", &cases); err != nil {
		return nil, err
	}
	if err := readJSON(root+"/fixtures/session-retrieval.cases.json", &sessions); err != nil {
		return nil, err
	}
	for _, s := range sessions {
		for _, t := range s.Turns {
			t.CaseID = fmt.Sprintf("%s/%d", s.CaseID, t.TurnIndex)
			t.Query = t.UserMessage
			cases = append(cases, t)
		}
	}

	return runPrecision(ctx, embed, selected, seed, cases)
}

func runPrecision(ctx context.Context, embed memo.EmbedBatchFunc, selected map[string]float64, seed []belief, cases []precisionCase) ([]Result, error) {
	banks := map[string]*memo.Bank{}
	var results []Result
	for _, c := range cases {
		prior := seed

		// Apply writes after the turn, even if unsampled. Alias edits never
		// change plain Recall, which indexes only the original content.
		if b := c.CreateBeliefAtTurn; b != nil {
			seed = append(seed, *b)
		}
		if _, ok := selected[c.CaseID]; selected != nil && !ok {
			continue
		}
		v := c.view(prior)
		if len(v.ids) > 0 && strings.TrimSpace(c.Query) != "" {
			key := strings.Join(v.ids, "\x00")
			bank := banks[key]
			if bank == nil {
				var closeBank func()
				var err error
				bank, closeBank, err = newBank(ctx, embed)
				if err != nil {
					return nil, err
				}
				defer closeBank()
				for i, id := range v.ids {
					m := memo.Message{ID: id, Speaker: "record", Text: v.records[id].Content, At: time.Unix(int64(i+1), 0).UTC()}
					if err := bank.Record(ctx, id, []memo.Message{m}); err != nil {
						return nil, fmt.Errorf("record %s: %w", id, err)
					}
				}
				banks[key] = bank
			}
			for ep, err := range bank.Recall(ctx, c.Query) {
				if err != nil {
					return nil, fmt.Errorf("recall %s: %w", c.CaseID, err)
				}
				if _, ok := v.records[ep.ID]; !ok || slices.Contains(v.relevant, ep.ID) {
					return nil, fmt.Errorf("invalid recall %s for %s", ep.ID, c.CaseID)
				}
				v.relevant = append(v.relevant, ep.ID)
			}
			v.expand()
		}
		r := Result{ID: c.CaseID, Question: c.Query, Answer: strings.Join(v.relevant, ",")}
		if c.matches(v) {
			r.Score = 1
		}
		results = append(results, r)
	}
	return results, nil
}

type beliefView struct {
	pinned, questions, ids, relevant []string
	records                          map[string]belief
	limit                            int
	persona                          string
}

func (c precisionCase) view(seed []belief) beliefView {
	v := beliefView{records: map[string]belief{}, limit: 20}
	questions := 15
	if c.Budget.MaxBeliefs != nil {
		v.limit = *c.Budget.MaxBeliefs
	}
	if c.Budget.MaxQuestions != nil {
		questions = *c.Budget.MaxQuestions
	}
	if c.UserID == "" {
		c.UserID = "test-user"
	}
	if c.UserID == "test-user" {
		v.persona = precisionPersona
	}
	for _, b := range seed {
		if b.User != c.UserID || b.Resolved != "" || !slices.ContainsFunc(b.Scope, func(s string) bool { return slices.Contains(c.Scope, s) }) {
			continue
		}
		switch {
		case b.Type == "open_question":
			if b.Pinned && len(v.questions) < questions {
				v.questions = append(v.questions, b.ID)
			}
		case b.Superseded != "":
			continue
		case b.Pinned:
			if len(v.pinned) < v.limit {
				v.pinned = append(v.pinned, b.ID)
			}
		default:
			v.ids = append(v.ids, b.ID)
			v.records[b.ID] = b
		}
	}
	v.limit -= len(v.pinned)
	if v.limit == 0 {
		v.ids = nil
	}
	return v
}

func (v *beliefView) expand() {
	for _, id := range v.relevant {
		for _, p := range v.records[id].Participants {
			if _, ok := v.records[p]; ok && !slices.Contains(v.relevant, p) {
				v.relevant = append(v.relevant, p)
			}
		}
	}
	v.relevant = v.relevant[:min(len(v.relevant), v.limit)]
}

func (r beliefRule) matches(ids []string) bool {
	for _, id := range slices.Concat(r.MustInclude, r.ShouldInclude) {
		if !slices.Contains(ids, id) {
			return false
		}
	}
	return !slices.ContainsFunc(r.MustExclude, func(id string) bool { return slices.Contains(ids, id) })
}

func (c precisionCase) matches(v beliefView) bool {
	e := c.Expect
	p := e.PersonaPrelude
	if p.NonEmpty && v.persona == "" || p.IsNull && v.persona != "" {
		return false
	}
	for _, s := range p.Contains {
		if !strings.Contains(v.persona, s) {
			return false
		}
	}
	for _, s := range p.MustNotContain {
		if strings.Contains(v.persona, s) {
			return false
		}
	}
	r := e.RelevantBeliefs
	union := slices.Concat(v.pinned, v.relevant)
	if !e.PinnedFacts.matches(v.pinned) || !e.OpenQuestions.matches(v.questions) || !r.matches(union) {
		return false
	}
	for _, id := range e.NoiseCheck.MustNotSurface {
		if slices.Contains(union, id) {
			return false
		}
	}
	n := len(v.relevant)
	if n < r.MinCount || r.MaxCount != nil && n > *r.MaxCount {
		return false
	}
	if r.ShouldOnlyInclude != nil {
		if n != len(r.ShouldOnlyInclude) {
			return false
		}
		for _, id := range r.ShouldOnlyInclude {
			if !slices.Contains(v.relevant, id) {
				return false
			}
		}
	}
	for _, pair := range r.OrderedBefore {
		a, b := slices.Index(v.relevant, pair[0]), slices.Index(v.relevant, pair[1])
		if a < 0 || a >= b {
			return false
		}
	}
	return true
}
