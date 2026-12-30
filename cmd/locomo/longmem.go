package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/kelindar/memo"
	routing "github.com/kelindar/memo/internal/reader"
	"github.com/kelindar/s3"
	"github.com/kelindar/s3/aws"
	"github.com/kelindar/s3/mock"
	"github.com/kelindar/table"
	"golang.org/x/sync/errgroup"
)

type longTurn struct{ Role, Content string }

type longHistory struct {
	ID       string `json:"question_id"`
	Kind     string `json:"question_type"`
	Answer   any
	Question string
	Date     string       `json:"question_date"`
	Dates    []string     `json:"haystack_dates"`
	Sessions [][]longTurn `json:"haystack_sessions"`
}

func (r *router) longMemEval(ctx context.Context, batch int, prepare bool) error {
	data, err := os.ReadFile(".locomo/lme.json")
	if err != nil {
		return err
	}
	var histories []longHistory
	if err = json.Unmarshal(data, &histories); err != nil {
		return err
	}
	if len(histories) != 500 {
		return fmt.Errorf("expected 500 histories, got %d", len(histories))
	}
	groups, needed := longGroups(histories, batch)
	if !prepare {
		if batch > 20 || batch == 0 && r.limit != 0 {
			return errors.New("read batches are 1..20 or 0 for offline replay")
		}
		if batch > 0 {
			histories = histories[(batch-1)*25 : batch*25]
		}
		return r.readLong(ctx, histories, groups, needed, batch)
	}
	if batch > (len(groups)+499)/500 || batch == 0 && r.limit != 0 {
		return errors.New("invalid preparation batch")
	}
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(32)
	for i, inputs := range groups {
		if batch > 0 && i/500+1 != batch {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		g.Go(func() error {
			_, err := r.qwenBatch(ctx, inputs, 512)
			if err != nil {
				return fmt.Errorf("group %d: %w", i, err)
			}
			return nil
		})
	}
	return g.Wait()
}

// Only identical embedding inputs can be shared across independent histories.
func longGroups(histories []longHistory, batch int) ([][]string, map[int]bool) {
	seen := map[string]int{}
	needed := map[int]bool{}
	var selected bool
	var groups [][]string
	var group []string
	size := 0
	add := func(s string) {
		if i, ok := seen[s]; ok {
			if selected {
				needed[i] = true
			}
			return
		}
		if len(group) > 0 && (len(group) == 128 || size+len(s) > 26000) {
			groups = append(groups, group)
			group = nil
			size = 0
		}
		seen[s] = len(groups)
		if selected {
			needed[len(groups)] = true
		}
		group = append(group, s)
		size += len(s)
	}
	for i, h := range histories {
		selected = batch == 0 || i/25+1 == batch
		add(instruction + h.Question)
		for _, session := range h.Sessions {
			for _, turn := range session {
				for _, part := range sentences(turn.Content) {
					add(strings.TrimSpace(turn.Role) + ": " + part + "\n")
				}
			}
		}
	}
	groups = append(groups, group)
	log.Printf("%d unique embeddings in %d groups", len(seen), len(groups))
	return groups, needed
}

type longResult struct {
	ID          string `json:"question_id"`
	Hypothesis  string `json:"hypothesis"`
	Evidence    string `json:"evidence"`
	Correct     bool   `json:"correct"`
	RetrievalUS int64  `json:"retrieval_us"`
}

func (r *router) readLong(ctx context.Context, histories []longHistory, groups [][]string, needed map[int]bool, batch int) error {
	r.openAI = credential("OPENAI")
	r.lunaFlex = true
	if r.limit > 0 && r.openAI == "" {
		return errors.New("missing OPENAI")
	}
	cache := make(map[string][]float32, len(needed)*128)
	for i, inputs := range groups {
		if !needed[i] {
			continue
		}
		v, err := r.qwenBatch(ctx, inputs, 512)
		if err != nil {
			return fmt.Errorf("prepare group %d (batch %d): %w", i, i/500+1, err)
		}
		for j, s := range inputs {
			cache[s] = v[j]
		}
	}
	results := make([]longResult, len(histories))
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(12)
	for i, h := range histories {
		if ctx.Err() != nil {
			break
		}
		g.Go(func() error {
			result, err := r.longAnswer(ctx, h, r.liveEmbed(cache))
			if err != nil {
				return fmt.Errorf("history %s: %w", h.ID, err)
			}
			results[i] = result
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	correct := 0
	for _, result := range results {
		if result.Correct {
			correct++
		}
		if err := enc.Encode(result); err != nil {
			return err
		}
	}
	log.Printf("batch %d: %d/%d correct", batch, correct, len(results))
	path := fmt.Sprintf(".locomo/long-%02d.jsonl", batch)
	if r.benchOutput != "" {
		path = r.benchOutput
	}
	return os.WriteFile(path, buf.Bytes(), 0600)
}

const longDate = "2006/01/02 (Mon) 15:04"

func (h longHistory) page(i int) ([]memo.Message, error) {
	at, err := time.Parse(longDate, h.Dates[i])
	if err != nil {
		return nil, err
	}
	var page []memo.Message
	for j, t := range h.Sessions[i] {
		if strings.TrimSpace(t.Content) == "" {
			continue
		}
		page = append(page, memo.Message{ID: fmt.Sprintf("%d-%d", i, j), At: at.Add(time.Duration(j) * time.Nanosecond), Speaker: t.Role, Text: t.Content})
	}
	return page, nil
}

func (r *router) longAnswer(ctx context.Context, h longHistory, embed embedder) (longResult, error) {
	result := longResult{ID: h.ID}
	if len(h.Dates) != len(h.Sessions) {
		return result, errors.New("misaligned sessions")
	}
	date, err := time.Parse(longDate, h.Date)
	if err != nil {
		return result, err
	}
	server := mock.New("locomo", "us-east-1")
	defer server.Close()
	key := aws.DeriveKey(server.URL(), "access", "secret", "us-east-1", "s3")
	store, err := table.New("s3://locomo/test", table.WithBucket(s3.NewBucket(key, "locomo")), table.WithFlushInterval(time.Millisecond))
	if err != nil {
		return result, err
	}
	defer store.Close(ctx)
	var start time.Time
	reader := memo.GenerateFunc(func(ctx context.Context, prompt string) (string, error) {
		if text, ok := strings.CutPrefix(prompt, routing.Read); ok {
			result.RetrievalUS = time.Since(start).Microseconds()
			text, ok = strings.CutSuffix(text, "\nQuestion from user on "+date.Format(time.DateOnly)+": "+h.Question)
			if !ok || len(text) > 8192 {
				return "", errors.New("invalid evidence packet")
			}
			result.Evidence = text
		}
		return r.generate(ctx, prompt)
	})
	bank, err := memo.Open(ctx, store, "history", memo.Config{Generator: reader, Embedder: embed, Dims: 512})
	if err != nil {
		return result, err
	}
	for i := range h.Sessions {
		page, err := h.page(i)
		if err != nil {
			return result, err
		}
		if err = bank.Record(ctx, fmt.Sprintf("session_%d", i), page); err != nil {
			return result, err
		}
	}
	start = time.Now()
	result.Hypothesis, err = bank.AnswerAt(ctx, h.Question, date, 8192)
	if err != nil {
		return result, err
	}
	out, err := r.generate(ctx, h.judgePrompt(result.Hypothesis))
	if err != nil {
		return result, err
	}
	var grade struct{ Correct *bool }
	if json.Unmarshal([]byte(out), &grade) != nil || grade.Correct == nil {
		return result, errors.New("invalid judgment")
	}
	result.Correct = *grade.Correct
	return result, nil
}

// Adapt LongMemEval's get_anscheck_prompt criteria to the harness's JSON output.
func (h longHistory) judgePrompt(answer string) string {
	rule := "Accept a response containing the correct answer, an equivalent answer, or all intermediate steps to get it. Reject a subset of the required information."
	switch {
	case strings.Contains(h.ID, "_abs"):
		rule = "The question is unanswerable. Accept if the response recognizes insufficient information or explains that the specific information requested is absent."
	case h.Kind == "single-session-preference":
		rule = "The reference is a personalization rubric. Accept if the response correctly recalls and uses the user's personal information. It need not cover all points."
	case h.Kind == "temporal-reasoning":
		rule += " Allow an off-by-one error in a count of days, weeks, months or other time units."
	case h.Kind == "knowledge-update":
		rule += " Accept an answer that also mentions previous information if it gives the required updated answer."
	}
	return fmt.Sprintf("Grade the model response. %s Return JSON only {\"correct\":true} or {\"correct\":false}.\nQuestion: %s\nReference: %v\nModel response: %s", rule, h.Question, h.Answer, answer)
}
