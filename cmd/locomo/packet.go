package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	routing "github.com/kelindar/memo/internal/reader"
	"golang.org/x/sync/errgroup"
)

// A frozen packet is read once. The optional score input is only used after reading.
type packetJob struct {
	ID, Question, Date, Packet string
	ReaderInstructions         string
	JudgePrompt                string
	JudgeModel                 string
	Grade                      string
	Reference                  any
	Category                   int
	Kind                       string
}

type packetResult struct {
	ID, Answer string
	Correct    *bool
}

func (r *router) readFrozenPackets(ctx context.Context, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var jobs []packetJob
	if err = json.Unmarshal(data, &jobs); err != nil {
		return err
	}
	if len(jobs) == 0 {
		return errors.New("no packets")
	}
	r.openAI = credential("OPENAI")
	r.lunaFlex = true
	if r.limit > 0 && r.openAI == "" {
		return errors.New("missing OPENAI")
	}
	results := make([]packetResult, len(jobs))
	g, work := errgroup.WithContext(ctx)
	g.SetLimit(12)
	for i, j := range jobs {
		if work.Err() != nil {
			break
		}
		g.Go(func() error {
			result, err := r.readFrozenPacket(work, j)
			if err != nil {
				return fmt.Errorf("%s: %w", j.ID, err)
			}
			results[i] = result
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}
	b, err := json.Marshal(results)
	if err != nil {
		return err
	}
	return os.WriteFile(path+".out", b, 0600)
}

func packetPrompt(q, at, packet string) (string, error) {
	if len(packet) == 0 || len(packet) > 8192 || strings.TrimSpace(q) == "" {
		return "", errors.New("invalid evidence or query")
	}
	suffix := "\nQuestion: " + q
	if at != "" {
		suffix = "\nQuestion from user on " + at + ": " + q
	}
	return routing.Read + packet + suffix, nil
}

func (r *router) readFrozenPacket(ctx context.Context, j packetJob) (packetResult, error) {
	out := packetResult{ID: j.ID}
	if j.JudgePrompt != "" {
		if j.Packet != "" || j.Question != "" {
			return out, errors.New("judge requests must be separate from reading")
		}
		id := model
		if j.JudgeModel != "" {
			if j.JudgeModel != terra {
				return out, errors.New("unknown calibration judge")
			}
			id = terra
		}
		value, err := r.chat(ctx, id, j.JudgePrompt)
		out.Answer = value
		return out, err
	}
	prompt, err := packetPrompt(j.Question, j.Date, j.Packet)
	if err != nil {
		return out, err
	}
	if j.ReaderInstructions != "" {
		prompt = j.ReaderInstructions + "\n" + prompt
	}
	raw, err := r.generate(ctx, prompt)
	if err != nil {
		return out, err
	}
	var reply struct{ Answer string }
	if json.Unmarshal([]byte(raw), &reply) != nil || strings.TrimSpace(reply.Answer) == "" {
		return out, errors.New("invalid answer")
	}
	out.Answer = reply.Answer
	switch j.Grade {
	case "locomo":
		scores, err := r.grade(ctx, question{Question: j.Question, Answer: j.Reference, Category: j.Category}, []string{out.Answer})
		if err != nil {
			return out, err
		}
		out.Correct = &scores[0]
	case "longmemeval":
		h := longHistory{ID: j.ID, Kind: j.Kind, Question: j.Question, Answer: j.Reference}
		raw, err = r.generate(ctx, h.judgePrompt(out.Answer))
		if err != nil {
			return out, err
		}
		var grade struct{ Correct *bool }
		if json.Unmarshal([]byte(raw), &grade) != nil || grade.Correct == nil {
			return out, errors.New("invalid judgment")
		}
		out.Correct = grade.Correct
	case "":
	default:
		return out, errors.New("unknown grader")
	}
	return out, nil
}
