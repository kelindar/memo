// Package config shares query settings with the offline benchmark runner.
package config

import (
	"context"
	"time"

	"github.com/kelindar/memo/internal/reader"
	"github.com/kelindar/table"
)

type Options struct {
	Dimensions int
	Store      *table.Store
	Generate   func(context.Context, string) (string, error)
	Limit      int
	Count      func(string) int
	At         time.Time
	Rewrites   []string

	// The runner can cache the complete reader input or request the original packing control.
	Snapshot   *reader.Evidence
	SinglePass bool
}

// Read copies the bank budget without carrying over the store or generator.
func (o Options) Read() Options {
	return Options{Limit: o.Limit, Count: o.Count}
}
