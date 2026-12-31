package bench

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kelindar/memo"
	"github.com/kelindar/memo/internal/reader"
	"golang.org/x/sync/errgroup"
)

type Scores map[string]map[string]float64

func openRanks() (*sql.DB, error) {
	if err := os.MkdirAll(".locomo/bench", 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:.locomo/bench/ranks.sqlite?_pragma=busy_timeout(30000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("CREATE TABLE IF NOT EXISTS rankings (key BLOB PRIMARY KEY, value BLOB NOT NULL) WITHOUT ROWID"); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

var sizes = map[string]int{"supportbench": 114, "precision": 89, "realtalk": 728, "locomo": 1986, "longmemeval": 500, "beam1M": 700, "beam10M": 200}

func Suites() []string {
	return slices.Sorted(maps.Keys(sizes))
}

const DefaultEvidence = 8192

type Report struct {
	EvidenceBytes int
	Internal      bool `json:",omitempty"`
	Results       map[string][]Result
	Calls         int
	USD           float64
}

type Options struct {
	EvidenceBytes  int
	Full           bool
	SinglePass     bool
	Budget         float64
	FillEmbeddings bool
	Progress       io.Writer
}

func Run(ctx context.Context, datasets []string, opts Options) (Report, error) {
	full, budget := opts.Full, opts.Budget
	report := Report{Internal: !full, Results: map[string][]Result{}}
	if math.IsNaN(budget) || budget < 0 || budget >= 0.10 {
		return report, fmt.Errorf("budget must be zero or below $0.10")
	}
	if opts.EvidenceBytes == 0 {
		opts.EvidenceBytes = DefaultEvidence
	}
	if opts.EvidenceBytes < 1 || opts.EvidenceBytes > 48*1024 {
		return report, fmt.Errorf("evidence must be between 1 and 49152 bytes")
	}
	report.EvidenceBytes = opts.EvidenceBytes
	var base Scores
	var err error
	if !full {
		base, err = Baseline()
		if err != nil {
			return report, err
		}
		for _, ds := range datasets {
			if len(base[ds]) == 0 {
				return report, fmt.Errorf("missing frozen reference for %s", ds)
			}
		}
	}
	db, err := openResponses()
	if err != nil {
		return report, err
	}
	defer db.Close()
	if _, err = db.Exec("CREATE TABLE IF NOT EXISTS vectors (key BLOB PRIMARY KEY, value BLOB NOT NULL) WITHOUT ROWID"); err != nil {
		return report, err
	}
	ranks, err := openRanks()
	if err != nil {
		return report, err
	}
	defer ranks.Close()
	rev, err := revision()
	if err != nil {
		return report, err
	}
	m := openModels(db, budget)
	if !opts.FillEmbeddings {
		m.routerKey = ""
	}
	r := retrieval{ranks, rev, m.vectors, opts.EvidenceBytes}
	if opts.FillEmbeddings && budget > 0 {
		// Accounts share manuals. Serialize cache fills to avoid paying for them twice.
		var fill sync.Mutex
		r.embed = func(ctx context.Context, texts []string) ([][]float32, error) {
			fill.Lock()
			defer fill.Unlock()
			return m.vectors(ctx, texts)
		}
	}
	for _, ds := range datasets {
		selected := base[ds]
		n := sizes[ds]
		if !full {
			n = len(selected)
		}
		if n == 0 {
			return report, fmt.Errorf("unknown or empty suite %q", ds)
		}
		if opts.Progress != nil {
			fmt.Fprintf(opts.Progress, "Running %s (%d cases)\n", ds, n)
		}
		var rows []Result
		if ds == "precision" {
			rows, err = precision(ctx, r.embed, selected)
		} else {
			rows, err = measure(ctx, ds, selected, r, m, opts.SinglePass)
		}
		report.Calls, report.USD = m.usage()
		if err != nil {
			return report, fmt.Errorf("%s: %w", ds, err)
		}
		if len(rows) != n {
			return report, fmt.Errorf("%s: got %d results, expected %d", ds, len(rows), n)
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
		for i, row := range rows {
			_, ok := selected[row.ID]
			if (!full && !ok) || row.ID == "" || (i > 0 && rows[i-1].ID == row.ID) {
				return report, fmt.Errorf("unexpected or duplicate ID %s", row.ID)
			}
		}
		report.Results[ds] = rows
	}
	return report, nil
}

func visitHistories(ctx context.Context, ds string, selected map[string]float64, work func(context.Context, History) error) error {
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(3)
	visit := func(h History) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		g.Go(func() error { return work(ctx, h) })
		return nil
	}
	var err error
	if ds == "supportbench" {
		err = support(selected, visit)
	} else {
		err = histories(ds, selected, visit)
	}
	if e := g.Wait(); e != nil {
		return e
	}
	return err
}

func measure(ctx context.Context, ds string, selected map[string]float64, r retrieval, m *models, singlePass bool) ([]Result, error) {
	judge, err := judgeTemplate(ds)
	if err != nil {
		return nil, err
	}
	var mu sync.Mutex
	var rows []Result
	err = visitHistories(ctx, ds, selected, func(ctx context.Context, h History) error {
		if !singlePass && h.datedConversation() {
			results, err := m.dated(ctx, ds, h, r.limit, r.embed)
			if err != nil {
				return err
			}
			mu.Lock()
			rows = append(rows, results...)
			mu.Unlock()
			return nil
		}
		packets, err := r.packets(ctx, h)
		if err != nil {
			return err
		}
		// Limit concurrent model requests across the three active histories.
		group, ctx := errgroup.WithContext(ctx)
		group.SetLimit(2)
		for i, c := range h.Cases {
			if ctx.Err() != nil {
				break
			}
			group.Go(func() error {
				row, err := m.evaluate(ctx, ds, c, packets[i], judge)
				if err != nil {
					return fmt.Errorf("%s: %w", c.ID, err)
				}
				mu.Lock()
				rows = append(rows, row)
				mu.Unlock()
				return nil
			})
		}
		return group.Wait()
	})
	return rows, err
}

func (h History) datedConversation() bool {
	return len(h.Cases) > 0 && !slices.ContainsFunc(h.Cases, func(c Case) bool {
		return c.Date == "" || c.Instructions != "" || c.Prefix != "" || len(c.Rubric) > 0
	})
}

const answerFormat = "\nReturn a non-empty string in the answer field, including when abstaining."

// Explicit question dates let the public reader resolve updates and retries.
// Keep the original packet in the report for comparison with the single pass.
func (m *models) dated(ctx context.Context, ds string, h History, limit int, embed memo.EmbedBatchFunc) ([]Result, error) {
	var first string
	generate := memo.GenerateFunc(func(ctx context.Context, prompt string) (string, error) {
		if first == "" {
			first = prompt
		}
		raw, err := m.generate(ctx, prompt)
		if err != nil {
			return "", err
		}
		// Even an explicit abstention must supply the string required by AnswerAt.
		if strings.HasPrefix(prompt, reader.Read) || strings.HasPrefix(prompt, reader.Reason) || strings.HasPrefix(prompt, reader.Nearby) {
			var reply struct{ Answer string }
			if json.Unmarshal([]byte(raw), &reply) == nil && strings.TrimSpace(reply.Answer) == "" {
				return m.generate(ctx, prompt+answerFormat)
			}
		}
		return raw, nil
	})
	bank, closeBank, err := openBank(ctx, embed, generate)
	if err != nil {
		return nil, err
	}
	defer closeBank()
	for i, ms := range h.Messages {
		if err := bank.Record(ctx, strconv.Itoa(i), ms); err != nil {
			return nil, err
		}
	}
	var rows []Result
	for _, c := range h.Cases {
		at, err := time.Parse(time.DateOnly, c.Date)
		if err != nil {
			return nil, err
		}
		first = ""
		answer, err := bank.AnswerAt(ctx, c.Question, at, limit)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.ID, err)
		}
		suffix := strings.TrimPrefix(c.readerPrompt(""), reader.Read)
		packet := strings.TrimSuffix(strings.TrimPrefix(first, reader.Read), suffix)
		if packet == "" || len(packet) > limit || c.readerPrompt(packet) != first {
			return nil, fmt.Errorf("%s: invalid first reading", c.ID)
		}
		score, err := m.grade(ctx, ds, c, answer)
		if err != nil {
			return nil, err
		}
		rows = append(rows, Result{ID: c.ID, Kind: c.Kind, Category: c.Category, Question: c.Question, Packet: packet, Answer: answer, Score: score})
	}
	return rows, nil
}
