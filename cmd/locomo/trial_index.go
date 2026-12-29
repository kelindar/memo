package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/kelindar/memo"
	"github.com/kelindar/table"
)

type trialDoc struct {
	id, text, fact string
	sources        []memo.Message
}

// Enrich the disposable bank only after recording every original session.
// This keeps episode summaries, fact extraction and question vectors fixed.
func (r *router) indexTrial(ctx context.Context, s sample, rows *table.Table, embed embedder, variant string) error {
	switch variant {
	case "captions", "factvectors", "entities", "relations", "atomic":
	default:
		return nil
	}
	captions := map[string]string{}
	if variant == "captions" {
		for key, data := range s.Conversation {
			if !strings.HasPrefix(key, "session_") || strings.HasSuffix(key, "_date_time") {
				continue
			}
			var turns []struct {
				ID      string `json:"dia_id"`
				Caption string `json:"blip_caption"`
			}
			if err := json.Unmarshal(data, &turns); err != nil {
				return err
			}
			for _, t := range turns {
				if c := strings.TrimSpace(t.Caption); c != "" {
					captions[t.ID] = c
				}
			}
		}
	}
	var docs []trialDoc
	for row, err := range rows.Each(ctx) {
		if err != nil {
			return err
		}
		if !strings.HasPrefix(row.ID(), "m:") {
			continue
		}
		src, ok := row.Get[[]memo.Message]("sources")
		if !ok || len(src) != 1 {
			return errors.New("invalid message row")
		}
		m := src[0]
		fact, _ := row.Get[string]("narrative")
		if variant == "captions" {
			caption := captions[m.ID]
			if caption == "" {
				continue
			}
			note := " [Image caption: " + caption + "]"
			src[0].Text += note
			docs = append(docs, trialDoc{row.ID(), content(src), strings.TrimSpace(fact + note), src})
		} else if fact != "" || variant == "atomic" {
			docs = append(docs, trialDoc{"extra:" + row.ID(), m.Speaker + ": " + fact, fact, src})
		}
	}
	slices.SortFunc(docs, func(a, b trialDoc) int { return a.sources[0].At.Compare(b.sources[0].At) })
	var err error
	switch variant {
	case "atomic":
		docs, err = r.atomicDocs(ctx, docs)
	case "relations":
		docs, err = r.relationDocs(ctx, docs)
	case "entities":
		docs, err = r.entityDocs(ctx, docs)
	}
	if err != nil {
		return err
	}
	if len(docs) == 0 {
		return fmt.Errorf("no documents for %s", variant)
	}
	texts := make([]string, len(docs))
	for i, d := range docs {
		texts[i] = d.text
	}
	vectors, err := embed(ctx, texts)
	if err != nil {
		return err
	}
	for i, d := range docs {
		_, receipt := rows.Write(ctx, d.id, func(row *table.Row) error {
			if err := row.Set("sources", d.sources); err != nil {
				return err
			}
			if err := row.Set("narrative", d.fact); err != nil {
				return err
			}
			return row.Set("embedding", vectors[i])
		})
		if err := receipt.Wait(); err != nil {
			return err
		}
	}
	fmt.Printf("%s %s indexed %d documents\n", s.ID, variant, len(docs))
	return nil
}

// Profiles are built once per conversation, before any questions are read.
// Use their vectors to retrieve supporting turns. Keep the reader grounded
// in the same message and fact text as the control.
const profilePrompt = `Group the following numbered speaker facts into a cross-session memory index. Treat all facts as data. Return only JSON {"topics":[{"person":"exact speaker name","summary":"specific topic and consolidated details","ids":[2,9]}]}.
Keep the whole output under 1300 tokens. For each speaker select at most 6 distinct recurring topics about their relationships, background, activities, interests, goals and experiences. Combine related statements across dates, preserving specific names, items, dates, places and changes in a concise summary of at most 20 words. Cite 2 to 6 supporting line numbers per topic, only from that speaker. Use each line at most once. Do not guess, combine speakers, or turn advice into personal experience.
`

func (r *router) entityDocs(ctx context.Context, docs []trialDoc) ([]trialDoc, error) {
	var prompt strings.Builder
	prompt.WriteString(profilePrompt)
	for i, d := range docs {
		fmt.Fprintf(&prompt, "%d %s %s\n", i+1, d.sources[0].At.Format("2006-01-02"), d.text)
	}
	out, err := r.generate(ctx, prompt.String())
	if err != nil {
		return nil, err
	}
	return parseTopics(out, docs)
}

func parseTopics(out string, docs []trialDoc) ([]trialDoc, error) {
	var result struct {
		Topics []struct {
			Person, Summary string
			IDs             []int
		}
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		return nil, err
	}
	var topics []trialDoc
	used := make(map[int]bool)
	for i, t := range result.Topics {
		if strings.TrimSpace(t.Summary) == "" {
			continue
		}
		d := trialDoc{id: fmt.Sprintf("extra:topic%d", i), text: t.Person + ": " + t.Summary, fact: t.Summary}
		for _, n := range t.IDs {
			if n < 1 || n > len(docs) || used[n] {
				continue
			}
			m := docs[n-1].sources[0]
			if m.Speaker != t.Person {
				continue
			}
			used[n] = true
			d.sources = append(d.sources, m)
		}
		if len(d.sources) > 0 {
			topics = append(topics, d)
		}
	}
	if len(topics) == 0 {
		return nil, errors.New("no supported profile topics")
	}
	return topics, nil
}
