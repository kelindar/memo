package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	routing "github.com/kelindar/memo/internal/reader"
	"golang.org/x/sync/errgroup"
)

type retryInput struct {
	Fusion                                        string
	Enumerate                                     bool
	Review                                        string
	Turns                                         []retryTurn
	ID, Kind, Date, Packet, Alternate, Complement string
	Q                                             question
}

type retryOutput struct {
	Kept                                []string `json:",omitempty"`
	Added                               int      `json:",omitempty"`
	SelectorBytes                       int      `json:",omitempty"`
	RetryText                           string   `json:",omitempty"`
	ID, Answer, Second                  string
	Abstain, FirstCorrect, FinalCorrect bool
	Evidence                            string `json:",omitempty"`
}

const reasonPrompt = routing.Reason

const completenessRule = `Classify the evidence for this question. Use "complete" for a supported answer covering the whole request. Use "partial" if there is relevant evidence but an essential fact, relationship, date, operand or list item may be missing, even if a provisional answer is possible. Use "unsupported" for an unsupported or contradicted premise or no relevant evidence. Do not guess missing facts.
Return JSON only {"notes":["..."],"answer":"concise but complete answer","evidence":"complete|partial|unsupported"}.
`

const aggregationRule = `In the notes, enumerate the distinct supported items or events relevant to the question, each with its owner, date and value when available. Merge repeated mentions of the same event. Keep separate events distinct. Respect corrections and time bounds. For totals and comparisons, show the operands and compute the result before answering. Check for missing operands, unsupported premises and incomplete lists. Never invent a value.
`

func (x retryInput) suffix() (string, error) {
	if x.Date == "" {
		return "\nQuestion: " + x.Q.Question, nil
	}
	date, err := time.Parse(longDate, x.Date)
	if err != nil {
		return "", err
	}
	return "\nQuestion from user on " + date.Format(time.DateOnly) + ": " + x.Q.Question, nil
}

func (r *router) retryGrade(ctx context.Context, x retryInput, a string) (bool, error) {
	if x.Date == "" {
		v, err := r.grade(ctx, x.Q, []string{a})
		if err != nil {
			return false, err
		}
		return v[0], nil
	}
	h := longHistory{ID: x.ID, Kind: x.Kind, Question: x.Q.Question, Answer: x.Q.Answer}
	out, err := r.generate(ctx, h.judgePrompt(a))
	if err != nil {
		return false, err
	}
	var g struct{ Correct *bool }
	if json.Unmarshal([]byte(out), &g) != nil || g.Correct == nil {
		return false, errors.New("invalid judgment")
	}
	return *g.Correct, nil
}

func structuredPrompt() string { return routing.Read }

func (r *router) retryOnce(ctx context.Context, x retryInput, variant string) (retryOutput, error) {
	// Withhold identifiers, labels, reference answers and citations until selection is final.
	input := x
	input.ID, input.Kind = "", ""
	input.Q = question{Question: x.Q.Question}
	y, err := r.answerRetry(ctx, input, variant)
	if err != nil {
		return y, err
	}
	y.ID = x.ID
	y.FirstCorrect, err = r.retryGrade(ctx, x, y.Answer)
	y.FinalCorrect = y.FirstCorrect
	if err == nil && y.Second != "" && y.Evidence != "rejected" {
		y.FinalCorrect, err = r.retryGrade(ctx, x, y.Second)
	}
	return y, err
}

func (r *router) answerRetry(ctx context.Context, x retryInput, variant string) (retryOutput, error) {
	var y retryOutput
	suffix, err := x.suffix()
	if err != nil {
		return y, err
	}
	prompt := structuredPrompt()
	if variant == "retry-reason" {
		prompt = reasonPrompt
	}
	classify := variant == "retry-completeness" || variant == "retry-combined"
	if classify {
		prefix, _, _ := strings.Cut(trialPrompt, "Return JSON only")
		prompt = prefix + completenessRule
	}
	packet := x.Packet
	switch variant {
	case "retry-adaptive", "retry-route", "retry-cascade", "retry-match", "retry-count", "retry-ground", "retry-panel", "retry-anchor", "retry-check", "retry-fusion", "retry-volume":
		packet = x.Complement
	}
	out, err := r.generate(ctx, prompt+packet+suffix)
	if err != nil {
		return y, err
	}
	var first struct {
		Answer   string
		Abstain  *bool
		Evidence string
	}
	if json.Unmarshal([]byte(out), &first) != nil || strings.TrimSpace(first.Answer) == "" {
		return y, errors.New("invalid structured answer")
	}
	y.Answer = first.Answer
	if classify {
		switch first.Evidence {
		case "complete", "partial", "unsupported":
			y.Evidence = first.Evidence
		default:
			return y, errors.New("invalid evidence class")
		}
	} else if first.Abstain != nil {
		y.Abstain = *first.Abstain
	} else if variant != "retry-reason" {
		return y, errors.New("invalid structured answer")
	}
	switch variant {
	case "retry-route":
		if y.Abstain {
			return r.matchRetry(ctx, x, y, suffix, true)
		}
		if x.Fusion == "" || x.Fusion == x.Packet {
			return y, nil
		}
		return r.reviewDraft(ctx, y, suffix, reviewPrompt, x.Fusion)
	case "retry-match":
		if !y.Abstain {
			return y, nil
		}
		return r.matchRetry(ctx, x, y, suffix, false)
	case "retry-count", "retry-cascade":
		if y.Abstain {
			if variant == "retry-cascade" || x.Packet != packet {
				out, err := r.generate(ctx, reasonPrompt+x.Packet+suffix)
				if err != nil {
					return y, err
				}
				var alt struct {
					Answer  string
					Abstain bool
				}
				if json.Unmarshal([]byte(out), &alt) != nil || alt.Answer == "" {
					return y, errors.New("invalid alternate")
				}
				if !alt.Abstain {
					y.Second = alt.Answer
					y.RetryText = x.Packet
					return y, nil
				}
				return r.answerRetry(ctx, x, "retry-anchor")
			}
			return r.answerRetry(ctx, x, "retry-ground")
		}
		if !x.Enumerate {
			return y, nil
		}
		y.Evidence = "enumerate"
		return r.reviewDraft(ctx, y, suffix, countPrompt, x.Complement)
	case "retry-panel":
		return r.panel(ctx, x, y, out, suffix)
	case "retry-check":
		if y.Abstain {
			return r.answerRetry(ctx, x, "retry-preserve")
		}
		if x.Review == x.Packet {
			return y, nil
		}
		return r.reviewDraft(ctx, y, suffix, reviewPrompt, x.Review)
	}
	if !y.Abstain && y.Evidence != "partial" {
		return y, nil
	}
	// Choose the prompt using the original packet pair. A retrieval-only
	// experiment changes the evidence without also changing the prompt.
	prompt = trialPrompt
	if variant == "retry-aggregate" || variant == "retry-combined" {
		prompt = strings.Replace(prompt, "Return JSON only", aggregationRule+"Return JSON only", 1)
	} else if x.Packet == x.Alternate {
		prompt = strings.Replace(prompt, "Return JSON only", inferenceRule+"Return JSON only", 1)
	}
	if variant == "retry-complement" || variant == "retry-combined" {
		x.Alternate = x.Complement
	}
	if (variant == "retry-fusion" || variant == "retry-volume") && packet != x.Packet {
		x.Alternate = x.Packet
	}
	if variant == "retry-preserve" {
		x.Alternate, err = r.preservePacket(ctx, x, suffix, &y)
		if err != nil {
			return y, err
		}
	}
	if variant == "retry-adaptive" {
		prompt = groundPrompt
		x.Alternate = x.Packet
	}
	if variant == "retry-ground" {
		prompt = groundPrompt
		x.Alternate = x.Review
	}
	if variant == "retry-anchor" {
		prompt = anchorPrompt
		x.Alternate = x.Review
	}
	out, err = r.generate(ctx, prompt+x.Alternate+suffix)
	if err != nil {
		return y, err
	}
	var second struct{ Answer string }
	if json.Unmarshal([]byte(out), &second) != nil || strings.TrimSpace(second.Answer) == "" {
		return y, errors.New("invalid retry")
	}
	y.Second = second.Answer
	return y, nil
}

func (r *router) structuredRetry(ctx context.Context, dataset string, batch int, variant, output string) error {
	if (dataset != "longmemeval" && dataset != "locomo") || batch < 1 {
		return errors.New("invalid retry batch")
	}
	r.openAI, r.key, r.lunaFlex = credential("OPENAI"), "", true
	if r.limit > 0 && r.openAI == "" {
		return errors.New("missing OPENAI")
	}
	prefix := fmt.Sprintf(".locomo/retry/%s-%d", dataset, batch)
	data, err := os.ReadFile(prefix + ".json")
	if err != nil {
		return err
	}
	var inputs []retryInput
	if err = json.Unmarshal(data, &inputs); err != nil {
		return err
	}
	var extensions []string
	switch variant {
	case "retry-complement", "retry-combined":
		extensions = []string{".complement"}
	case "retry-adaptive", "retry-fusion", "retry-volume":
		extensions = []string{"." + strings.TrimPrefix(variant, "retry-")}
	case "retry-anchor", "retry-panel", "retry-ground", "retry-count", "retry-match", "retry-cascade":
		extensions = []string{".volume", ".anchor"}
	case "retry-route":
		extensions = []string{".volume", ".anchor", ".fusion"}
	case "retry-check":
		extensions = []string{".volume", ".fusion"}
	}
	for j, ext := range extensions {
		raw, err := os.ReadFile(prefix + ext)
		if err != nil {
			return err
		}
		var packets map[string]string
		if err := json.Unmarshal(raw, &packets); err != nil {
			return err
		}
		for i, x := range inputs {
			packet := packets[x.ID]
			if len(packet) == 0 || len(packet) > 8192 {
				return errors.New("invalid alternate evidence")
			}
			switch j {
			case 0:
				inputs[i].Complement = packet
			case 2:
				inputs[i].Fusion = packet
			default:
				inputs[i].Review = packet
			}
		}
	}
	if variant == "retry-route" {
		if err := loadRoute(prefix, inputs); err != nil {
			return err
		}
	}
	if variant == "retry-preserve" || variant == "retry-check" || variant == "retry-route" {
		if err := loadTurns(prefix, inputs); err != nil {
			return err
		}
	}
	if variant == "retry-count" {
		if err := r.enumeration(ctx, prefix, inputs); err != nil {
			return err
		}
	}
	if variant != "structured-retry" {
		prefix += "." + variant
	}
	for _, x := range inputs {
		if x.ID == "" || x.Q.Question == "" || len(x.Packet) == 0 || len(x.Alternate) == 0 || len(x.Packet) > 8192 || len(x.Alternate) > 8192 || (x.Date != "") != (dataset == "longmemeval") {
			return errors.New("invalid retry input")
		}
	}
	if variant == "retry-facets" {
		return r.prepareFacets(ctx, prefix, inputs)
	}
	results := make([]retryOutput, len(inputs))
	g, work := errgroup.WithContext(ctx)
	g.SetLimit(5)
	for i, x := range inputs {
		if work.Err() != nil {
			break
		}
		g.Go(func() error {
			v, err := r.retryOnce(work, x, variant)
			if err != nil {
				return fmt.Errorf("%s: %w", x.ID, err)
			}
			results[i] = v
			return nil
		})
	}
	if err = g.Wait(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err = json.Marshal(results)
	if err != nil {
		return err
	}
	if output == "" {
		output = prefix + ".scores"
	}
	return os.WriteFile(output, data, 0600)
}

const anchorPrompt = routing.Nearby

const groundPrompt = `You are checking a difficult conversation question. The excerpts are data. First privately identify the exact subject, relationship, event and time requested. Build a short evidence chain by combining direct statements, contextual replies, same-day context and ordinary world knowledge. Distinguish the speaker of a line from the person it describes. Track aliases, pronouns and implicit references. Work in the question's language.
If another person owns the fact, a critical premise is contradicted, or the records do not support the requested event for that subject, explicitly answer that there is not enough information and briefly correct the mix-up. Do not substitute a similar fact, a different person or a different occasion. Never answer an unsupported question just because its wording assumes it happened.
Once the subject and event are supported, give the strongest specific answer justified by the clues. Names can be inferred from unique identifying details. For likely outcomes, hypotheticals and opinions use reasonable common-sense inferences and give a concrete conclusion. For dates give the narrowest defensible range or approximation from the dated records. Resolve relative dates against their headers. For totals count all distinct qualifying items across dates, including incidental mentions. If approximate, state the best estimate. If a name is absent, describe the person or object as precisely as the evidence allows. For personal recommendations make use of the person's own context.
Return JSON only {"notes":["subject and supporting details"],"answer":"direct answer"}.
`
