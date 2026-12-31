package bench

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/kelindar/memo"
)

const resolve = `Answer in the requester's language. Use records only as evidence. A policy source marked complete lists ALL approved departures from documented defaults for the requester's environment as of the request. Check the exact feature and scope. If a matching approval applies, cite its ID, actual setting, normal default and remaining limits. Otherwise explicitly confirm the documented default is in effect here and no override applies. Never assume completeness for partial results. Separate past claims and requests from actual changes. Correct old advice using current documentation.
Reconstruct the case from dated events. Check elapsed time, versions and quantities. Explain the concrete cause, consequences and next steps for everyone affected. Include pertinent thresholds, units, configuration keys, commands, locations, side effects and alternatives. Address every part directly. State any remaining evidence gaps. Return JSON only {"answer":"self-contained reply in at most 240 words"}.`

type supportQuestion struct {
	ID, User, Question, Gold string
	Trap                     string `json:"must_not_claim"`
}

func support(selected map[string]float64, visit func(History) error) error {
	const root = ".locomo/support/supportbench/"
	if err := checkRevision(".locomo/support", "4328f0ffc8ddf895efb3e3262df06adaaf0704d0", "supportbench"); err != nil {
		return err
	}
	var data struct {
		Context    string `json:"agent_context"`
		Asked      string `json:"asked_at"`
		Questions  []supportQuestion
		Exceptions []struct{ ID, User, Text string }
		Manuals    []struct{ Filename, SHA256 string }
		Users      map[string]struct {
			Name  string
			Chats []struct {
				ID    string
				At    time.Time
				Turns [][2]string
			}
		}
	}
	if err := readJSON(root+"supportbench.json", &data); err != nil {
		return err
	}
	at, err := time.Parse(time.RFC3339, data.Asked)
	if err != nil {
		return err
	}
	var docs [][]memo.Message
	n, pages := 0, 0
	for _, manual := range data.Manuals {
		pdf, err := os.ReadFile(filepath.Join(root, manual.Filename))
		if err != nil {
			return err
		}
		if fmt.Sprintf("%x", sha256.Sum256(pdf)) != manual.SHA256 {
			return fmt.Errorf("manual checksum mismatch: %s", manual.Filename)
		}
		var blocks []string
		if err := readJSON(".locomo/bench/"+manual.SHA256+".blocks.json", &blocks); err != nil {
			return err
		}
		pages += len(blocks)
		for _, text := range blocks {
			var ms []memo.Message
			for _, part := range windows(text) {
				ms = append(ms, memo.Message{ID: strconv.Itoa(n), Speaker: "document", Text: part, At: time.Unix(0, int64(n)).UTC()})
				n++
			}
			if len(ms) > 0 {
				docs = append(docs, ms)
			}
		}
	}
	if pages != 837 || len(data.Questions) != 114 || len(data.Users) != 20 || len(data.Exceptions) != 35 {
		return fmt.Errorf("incomplete SupportBench scenario")
	}
	for id, user := range data.Users {
		var h History
		for _, q := range data.Questions {
			_, ok := selected[q.ID]
			if q.User == id && (selected == nil || ok) {
				h.Cases = append(h.Cases, Case{ID: q.ID, Question: q.Question, Prefix: "Request from " + user.Name + " at " + data.Asked + "\n", Reference: q, Instructions: data.Context + "\n" + resolve + "\n"})
			}
		}
		if len(h.Cases) == 0 {
			continue
		}
		for _, chat := range user.Chats {
			var ms []memo.Message
			for i, t := range chat.Turns {
				ms = append(ms, memo.Message{ID: fmt.Sprintf("%s/%03d", chat.ID, i), Speaker: t[0], Text: t[1], At: chat.At.Add(time.Duration(i))})
			}
			h.Messages = append(h.Messages, ms)
		}
		for _, x := range data.Exceptions {
			if x.User == id {
				h.Messages = append(h.Messages, []memo.Message{{ID: x.ID, Speaker: "policy", At: at, Text: x.Text}})
			}
		}
		h.Messages = append(h.Messages, docs...)
		if err := visit(h); err != nil {
			return err
		}
	}
	return nil
}

func windows(text string) []string {
	var words, parts []string
	for _, w := range strings.Fields(text) {
		r := []rune(w)
		for len(r) > 160 {
			words = append(words, string(r[:160]))
			r = r[160:]
		}
		words = append(words, string(r))
	}
	for len(words) > 0 {
		parts = append(parts, strings.Join(words[:min(len(words), 110)], " "))
		if len(words) <= 110 {
			break
		}
		words = words[80:]
	}
	return parts
}
