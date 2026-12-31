package bench

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"slices"
	"sort"
	"sync"

	"golang.org/x/sync/errgroup"
)

type Scores map[string]map[string]float64

func Baseline() (Scores, error) {
	var data map[string]map[string]any
	if err := readJSON("bench/smoke_baseline.json", &data); err != nil {
		return nil, err
	}
	scores := Scores{}
	for ds, rows := range data {
		scores[ds] = map[string]float64{}
		for id, v := range rows {
			switch x := v.(type) {
			case bool:
				if x {
					scores[ds][id] = 1
				} else {
					scores[ds][id] = 0
				}
			case float64:
				scores[ds][id] = x
			default:
				return nil, fmt.Errorf("invalid baseline %s/%s", ds, id)
			}
		}
	}
	return scores, nil
}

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

var sizes = map[string]int{"supportbench": 114, "precision": 89, "locomo": 1986, "longmemeval": 500, "beam1M": 700, "beam10M": 200}

func Suites() []string {
	return slices.Sorted(maps.Keys(sizes))
}

type Report struct {
	Results map[string][]Result
	Calls   int
	USD     float64
}

type Options struct {
	Full           bool
	Budget         float64
	FillEmbeddings bool
	Progress       io.Writer
}

func Run(ctx context.Context, datasets []string, opts Options) (Report, error) {
	full, budget := opts.Full, opts.Budget
	report := Report{Results: map[string][]Result{}}
	if math.IsNaN(budget) || budget < 0 || budget >= 0.10 {
		return report, fmt.Errorf("budget must be zero or below $0.10")
	}
	base, err := Baseline()
	if err != nil {
		return report, err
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
	r := retrieval{ranks, rev, m.vectors}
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
		n := len(selected)
		if n == 0 {
			return report, fmt.Errorf("unknown or empty suite %q", ds)
		}
		if full {
			selected = nil
			n = sizes[ds]
		}
		if opts.Progress != nil {
			fmt.Fprintf(opts.Progress, "Running %s (%d cases)\n", ds, n)
		}
		var rows []Result
		if ds == "precision" {
			rows, err = precision(ctx, r.embed, selected)
		} else {
			rows, err = measure(ctx, ds, selected, r, m)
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

func measure(ctx context.Context, ds string, selected map[string]float64, r retrieval, m *models) ([]Result, error) {
	judge, err := judgeTemplate(ds)
	if err != nil {
		return nil, err
	}
	var mu sync.Mutex
	var rows []Result
	err = visitHistories(ctx, ds, selected, func(ctx context.Context, h History) error {
		packets, err := r.packets(ctx, h)
		if err != nil {
			return err
		}
		for i, c := range h.Cases {
			row, err := m.evaluate(ctx, ds, c, packets[i], judge)
			if err != nil {
				return fmt.Errorf("%s: %w", c.ID, err)
			}
			mu.Lock()
			rows = append(rows, row)
			mu.Unlock()
		}
		return nil
	})
	return rows, err
}
