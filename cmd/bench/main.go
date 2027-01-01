package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/kelindar/memo/internal/bench"
	"github.com/spf13/cobra"
)

const smokePath = ".locomo/bench/go-smoke.json"

var suites = bench.Suites()

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := command().ExecuteContext(ctx); err != nil {
		os.Exit(1)
	}
}

func command() *cobra.Command {
	var full, fill, singlePass bool
	var budget float64
	var evidence, tokens int
	var output string
	root := &cobra.Command{Use: "bench", Short: "Run Memo's fixed regression samples offline", SilenceUsage: true, Args: cobra.NoArgs}
	run := &cobra.Command{Use: "run [support precision locomo longmemeval realtalk beam beam1M beam10M]", Short: "Measure selected suites or all suites", RunE: func(cmd *cobra.Command, args []string) error {
		ds, err := selectSuites(args)
		if err != nil {
			return err
		}
		if cmd.Flags().Changed("evidence-tokens") && (tokens <= 0 || cmd.Flags().Changed("evidence-bytes")) {
			return fmt.Errorf("choose one positive evidence limit")
		}
		if evidence <= 0 {
			return fmt.Errorf("evidence bytes must be positive")
		}
		if output == "" {
			output = smokePath
			if full {
				output = ".locomo/bench/go-full.json"
			}
		}
		if !full {
			rel, err := filepath.Rel(".locomo/bench", output)
			if err != nil || !filepath.IsLocal(rel) {
				return fmt.Errorf("internal reports must stay under .locomo/bench/")
			}
		}
		if full && budget > 0 {
			base, err := bench.Baseline()
			if err != nil {
				return err
			}
			// A newly registered suite has no previous score to improve on.
			if len(ds) == 1 && len(base) == len(suites)-1 && len(base[ds[0]]) == 0 && evidence == bench.DefaultEvidence && tokens == 0 && !singlePass {
				fmt.Fprintln(cmd.ErrOrStderr(), "Initial full evaluation of", ds[0])
			} else {
				smoke, err := bench.Run(cmd.Context(), ds, bench.Options{EvidenceBytes: evidence, EvidenceTokens: tokens, SinglePass: singlePass, Progress: cmd.ErrOrStderr()})
				if err != nil {
					return fmt.Errorf("offline smoke gate: %w", err)
				}
				improved, err := summary(smoke, base)
				if err != nil {
					return err
				}
				if !improved {
					return fmt.Errorf("no sample improvement, skipping paid full run")
				}
			}
		}
		r, err := bench.Run(cmd.Context(), ds, bench.Options{EvidenceBytes: evidence, EvidenceTokens: tokens, Full: full, SinglePass: singlePass, Budget: budget, FillEmbeddings: fill, Progress: cmd.ErrOrStderr()})
		fmt.Printf("%d API calls   $%.6f accounted\n", r.Calls, r.USD)
		if err != nil {
			return err
		}
		if err = r.Save(output); err != nil {
			return err
		}
		fmt.Println(output)
		_, err = display(r, full)
		return err
	}}
	run.Flags().IntVar(&tokens, "evidence-tokens", 0, "count evidence with o200k_base (maximum 8000)")
	run.Flags().IntVar(&evidence, "evidence-bytes", bench.DefaultEvidence, "per-read byte limit (excludes SupportBench tokens and PrecisionMemBench Recall)")
	run.Flags().BoolVar(&full, "full", false, "score every case in the selected suites")
	run.Flags().BoolVar(&singlePass, "single-pass", false, "use the original evidence and single-pass reader control")
	run.Flags().BoolVar(&fill, "fill-embeddings", false, "allow missing Qwen vectors to use the same budget")
	run.Flags().Float64Var(&budget, "budget", 0, "USD cap for this invocation (below 0.10, zero is offline)")
	run.Flags().StringVarP(&output, "out", "o", "", "JSON report path")
	root.RunE = run.RunE
	compare := &cobra.Command{Use: "compare BEFORE AFTER", Short: "Compare matched JSON reports", Args: cobra.ExactArgs(2), RunE: func(_ *cobra.Command, args []string) error {
		a, err := bench.ReadReport(args[0])
		if err != nil {
			return err
		}
		b, err := bench.ReadReport(args[1])
		if err != nil {
			return err
		}
		if len(a.Results) != len(b.Results) || a.Internal != b.Internal {
			return fmt.Errorf("suite selection changed")
		}
		_, err = summary(b, a.Scores())
		return err
	}}
	var path string
	failures := &cobra.Command{Use: "failures [suite]", Short: "List cases below full credit", Args: cobra.MaximumNArgs(1), RunE: func(_ *cobra.Command, args []string) error {
		ds, err := selectSuites(args)
		if err != nil {
			return err
		}
		r, err := bench.ReadReport(path)
		if err != nil {
			return err
		}
		if !r.Full() {
			return fmt.Errorf("failure listing requires a full report")
		}
		for _, name := range ds {
			if len(args) > 0 && r.Results[name] == nil {
				return fmt.Errorf("%s missing from report", name)
			}
			for _, row := range r.Results[name] {
				if row.Score < 1 {
					fmt.Printf("%s  %s  %.2f  %s\n  %s\n", name, row.ID, row.Score, row.Question, row.Answer)
				}
			}
		}
		return nil
	}}
	failures.Flags().StringVar(&path, "report", ".locomo/bench/go-full.json", "JSON report")
	cache := &cobra.Command{Use: "cache", Short: "Show SQLite cache sizes", Args: cobra.NoArgs, RunE: func(_ *cobra.Command, _ []string) error {
		s, err := bench.CacheInfo()
		fmt.Print(s)
		return err
	}}
	root.CompletionOptions.DisableDefaultCmd = true
	baseline := &cobra.Command{Use: "baseline FILE", Short: "Freeze private regression cases from a complete reference", Args: cobra.ExactArgs(1), RunE: func(_ *cobra.Command, args []string) error {
		r, err := bench.ReadReport(args[0])
		if err != nil {
			return err
		}
		return r.Freeze()
	}}
	root.AddCommand(run, compare, failures, cache, baseline)
	return root
}

func selectSuites(args []string) ([]string, error) {
	if len(args) == 0 {
		return suites, nil
	}
	var ds []string
	for _, arg := range args {
		if arg == "support" {
			arg = "supportbench"
		}
		matched := false
		for _, name := range suites {
			if strings.EqualFold(name, arg) || arg == "beam" && strings.HasPrefix(name, "beam") {
				matched = true
				if !slices.Contains(ds, name) {
					ds = append(ds, name)
				}
			}
		}
		if !matched {
			return nil, fmt.Errorf("unknown suite %q", arg)
		}
	}
	return ds, nil
}

func display(r bench.Report, full bool) (bool, error) {
	if full {
		return summary(r, nil)
	}
	base, err := bench.Baseline()
	if err != nil {
		return false, err
	}
	return summary(r, base)
}

func summary(r bench.Report, base bench.Scores) (bool, error) {
	stats, err := r.Compare(base)
	if err != nil {
		return false, err
	}
	improved, regressed := false, false
	if !r.Full() {
		for _, s := range stats {
			status := "unchanged"
			if s.Score < s.Before {
				regressed = true
				status = "regression"
			}
			if s.Score > s.Before {
				improved = true
				status = "improved"
			}
			fmt.Printf("internal  %-13s %s\n", s.Name, status)
		}
		if regressed {
			return false, fmt.Errorf("internal regression detected")
		}
		return improved, nil
	}
	header := "Suite             N    Score"
	if base != nil {
		header += "     Before    Paired"
	}
	lipgloss.Println(lipgloss.NewStyle().Bold(true).Render(header))
	for _, s := range stats {
		line := fmt.Sprintf("%-13s %5d  %6.2f%%", s.Name, s.Count, 100*s.Score)
		style := lipgloss.NewStyle()
		if base != nil {
			line += fmt.Sprintf("    %6.2f%%    +%d/-%d", 100*s.Before, len(s.Gains), len(s.Losses))
			if s.Score < s.Before {
				regressed = true
				style = style.Foreground(lipgloss.Color("1"))
			}
			if s.Score > s.Before {
				improved = true
				style = style.Foreground(lipgloss.Color("2"))
			}
		}
		lipgloss.Println(style.Render(line))
		if len(s.Gains) > 0 {
			fmt.Println("  gained", strings.Join(s.Gains, ", "))
		}
		if len(s.Losses) > 0 {
			fmt.Println("  lost", strings.Join(s.Losses, ", "))
		}
	}
	if regressed {
		return false, fmt.Errorf("full evaluation regression detected")
	}
	return improved, nil
}
