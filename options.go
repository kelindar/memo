package memo

import (
	"errors"
	"time"

	"github.com/kelindar/memo/internal/config"
	"github.com/kelindar/table"
)

type options = config.Options

// Option configures Open or a single read. Later budgets replace earlier ones.
type Option func(*options) error

// WithDimensions sets the embedder output width at Open. It defaults to 512.
// Search uses at most the first 512 components.
func WithDimensions(n int) Option {
	return func(o *options) error {
		if n <= 0 {
			return errors.New("memo: invalid embedding dimensions")
		}
		o.Dimensions = n
		return nil
	}
}

// WithStore borrows store for the bank's lifetime. Only valid at Open.
func WithStore(store *table.Store) Option {
	return func(o *options) error {
		if store == nil {
			return errors.New("memo: nil store")
		}
		o.Store = store
		return nil
	}
}

// WithGenerator enables Answer. Only valid at Open.
func WithGenerator(g Generator) Option {
	return func(o *options) error {
		if g == nil {
			return errors.New("memo: nil generator")
		}
		o.Generate = g.GenerateText
		return nil
	}
}

// WithBudget limits evidence to n UTF-8 bytes, including labels. The default is 8 KiB.
func WithBudget(n int) Option {
	return func(o *options) error {
		o.Limit, o.Count = n, nil
		return nil
	}
}

// WithTokens limits evidence to n tokens. The borrowed counter must be
// deterministic, nonnegative, zero on empty input and safe for concurrent reads.
func WithTokens(n int, count func(string) int) Option {
	return func(o *options) error {
		if count == nil {
			return errors.New("memo: nil token counter")
		}
		o.Limit, o.Count = n, count
		return nil
	}
}

// WithTime gives Answer a reference date in at's location. Zero omits it.
func WithTime(at time.Time) Option {
	return func(o *options) error { o.At = at; return nil }
}

// WithRewrites adds reference searches for one read. Dialogue-only banks
// skip them. Keep the phrases unchanged until the read returns.
func WithRewrites(phrases ...string) Option {
	return func(o *options) error {
		for _, q := range phrases {
			if !valid(q) {
				return errors.New("memo: empty rewrite")
			}
		}
		o.Rewrites = phrases
		return nil
	}
}

func configure(o options, opts []Option) (options, error) {
	for _, opt := range opts {
		if opt == nil {
			return o, errors.New("memo: nil option")
		}
		if err := opt(&o); err != nil {
			return o, err
		}
	}
	if o.Limit <= 0 {
		return o, errors.New("memo: evidence limit must be positive")
	}
	return o, nil
}
