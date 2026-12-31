package bench

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kelindar/memo"
)

// histories visits one conversation at a time. A nil selection includes all questions.
func histories(ds string, selected map[string]float64, visit func(History) error) error {
	include := func(id string) bool {
		_, ok := selected[id]
		return selected == nil || ok
	}
	switch ds {
	case "realtalk":
		return realTalk(include, visit)
	case "locomo":
		return locomoHistories(include, visit)
	case "longmemeval":
		return longMemEval(include, visit)
	case "beam1M", "beam10M":
		return beamHistories(strings.TrimPrefix(ds, "beam"), include, visit)
	default:
		return fmt.Errorf("unknown corpus %q", ds)
	}
}

func locomoHistories(include func(string) bool, visit func(History) error) error {
	var rows []struct {
		Sample       string `json:"sample_id"`
		Conversation map[string]json.RawMessage
		QA           []struct {
			Question string
			Answer   any
			Category int
		}
	}
	if err := readJSON("locomo10.json", &rows); err != nil {
		return err
	}
	for _, row := range rows {
		var h History
		for i, q := range row.QA {
			id := fmt.Sprintf("%s/%d", row.Sample, i)
			if include(id) {
				h.Cases = append(h.Cases, Case{ID: id, Question: q.Question, Category: q.Category, Reference: q.Answer})
			}
		}
		if len(h.Cases) == 0 {
			continue
		}
		for i := 1; ; i++ {
			key := "session_" + strconv.Itoa(i)
			raw, ok := row.Conversation[key]
			if !ok {
				break
			}
			var date string
			if err := json.Unmarshal(row.Conversation[key+"_date_time"], &date); err != nil {
				return fmt.Errorf("%s %s date: %w", row.Sample, key, err)
			}
			at, err := time.Parse("3:04 pm on 2 January, 2006", strings.ToLower(date))
			if err != nil {
				return err
			}
			var turns []struct {
				ID            string `json:"dia_id"`
				Speaker, Text string
			}
			if err := json.Unmarshal(raw, &turns); err != nil {
				return fmt.Errorf("%s %s: %w", row.Sample, key, err)
			}
			session := make([]memo.Message, len(turns))
			for j, t := range turns {
				session[j] = memo.Message{ID: t.ID, At: at.Add(time.Duration(j)), Speaker: t.Speaker, Text: t.Text}
			}
			h.Messages = append(h.Messages, session)
		}
		if err := visit(h); err != nil {
			return err
		}
	}
	return nil
}

func longMemEval(include func(string) bool, visit func(History) error) error {
	f, err := os.Open(".locomo/lme.json")
	if err != nil {
		return err
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
		return fmt.Errorf("expected LongMemEval array in %s", f.Name())
	}
	for dec.More() {
		var row struct {
			ID       string `json:"question_id"`
			Kind     string `json:"question_type"`
			Date     string `json:"question_date"`
			Question string
			Answer   any
			Dates    []string                           `json:"haystack_dates"`
			Sessions [][]struct{ Role, Content string } `json:"haystack_sessions"`
		}
		if err := dec.Decode(&row); err != nil {
			return fmt.Errorf("decode LongMemEval: %w", err)
		}
		if !include(row.ID) {
			continue
		}
		if len(row.Dates) != len(row.Sessions) || len(row.Date) < 10 {
			return fmt.Errorf("%s: invalid LongMemEval dates", row.ID)
		}
		q := Case{ID: row.ID, Kind: row.Kind, Question: row.Question, Reference: row.Answer, Date: strings.ReplaceAll(row.Date[:10], "/", "-")}
		h := History{Cases: []Case{q}}
		for i, turns := range row.Sessions {
			at, err := time.Parse("2006/01/02 (Mon) 15:04", row.Dates[i])
			if err != nil {
				return err
			}
			session := make([]memo.Message, 0, len(turns))
			for j, t := range turns {
				if strings.TrimSpace(t.Content) != "" {
					session = append(session, memo.Message{ID: fmt.Sprintf("%d-%d", i, j), At: at.Add(time.Duration(j)), Speaker: t.Role, Text: t.Content})
				}
			}
			h.Messages = append(h.Messages, session)
		}
		if err := visit(h); err != nil {
			return err
		}
	}
	_, err = dec.Token()
	return err
}

func checkRevision(repo, revision string, paths ...string) error {
	head, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		return fmt.Errorf("check checkout in %s: %w", repo, err)
	}
	if strings.TrimSpace(string(head)) != revision {
		return fmt.Errorf("%s requires revision %s", repo, revision)
	}
	args := append([]string{"-C", repo, "diff", "--quiet", "HEAD", "--"}, paths...)
	if err := exec.Command("git", args...).Run(); err != nil {
		return fmt.Errorf("verify clean sources in %s: %w", repo, err)
	}
	return nil
}

func beamHistories(scale string, include func(string) bool, visit func(History) error) error {
	const repo = ".locomo/beam-src"
	const revision = "b2da22eac88bb0874c64665f13457eb99835774a"
	if err := checkRevision(repo, revision, "chats/"+scale, "src/prompts.py"); err != nil {
		return err
	}
	files, err := filepath.Glob(repo + "/chats/" + scale + "/*/topic.json")
	if err != nil {
		return err
	}
	if len(files) != map[string]int{"1M": 35, "10M": 10}[scale] {
		return fmt.Errorf("incomplete BEAM %s split (%d conversations)", scale, len(files))
	}
	for _, file := range files {
		var topic struct{ Category string }
		if err := readJSON(file, &topic); err != nil {
			return err
		}
		folder := filepath.Dir(file)
		cid := scale + "/" + filepath.Base(folder)
		var probes map[string][]struct {
			Question string
			Rubric   []string
		}
		if err := readJSON(filepath.Join(folder, "probing_questions", "probing_questions.json"), &probes); err != nil {
			return err
		}
		if len(probes) != 10 {
			return fmt.Errorf("incomplete BEAM probes for %s", cid)
		}
		var h History
		for _, ability := range slices.Sorted(maps.Keys(probes)) {
			if len(probes[ability]) != 2 {
				return fmt.Errorf("incomplete BEAM probes for %s", cid)
			}
			for i, p := range probes[ability] {
				id := fmt.Sprintf("%s/%s/%d", cid, ability, i)
				if include(id) {
					h.Cases = append(h.Cases, Case{Kind: topic.Category, ID: id, Question: p.Question, Rubric: p.Rubric})
				}
			}
		}
		if len(h.Cases) == 0 {
			continue
		}
		messages, err := beamMessages(folder, scale)
		if err != nil {
			return fmt.Errorf("%s: %w", cid, err)
		}
		h.Messages = messages
		if err := visit(h); err != nil {
			return err
		}
	}
	return nil
}

type beamBatch struct {
	Turns [][]struct {
		Role, Content, Index string
		Anchor               string `json:"time_anchor"`
	}
}

func beamMessages(folder, scale string) ([][]memo.Message, error) {
	path := filepath.Join(folder, "chat_trunecated.json")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		path = filepath.Join(folder, "chat.json")
	}
	var batches []beamBatch
	if scale == "10M" {
		// Each 10M plan wraps a list of batches under a single numbered key.
		var plans []map[string][]beamBatch
		if err := readJSON(path, &plans); err != nil {
			return nil, err
		}
		for _, plan := range plans {
			if len(plan) != 1 {
				return nil, fmt.Errorf("invalid BEAM plan in %s", path)
			}
			for _, items := range plan {
				batches = append(batches, items...)
			}
		}
	} else if err := readJSON(path, &batches); err != nil {
		return nil, err
	}
	date := time.Unix(0, 0).UTC()
	position := 0
	var sessions [][]memo.Message
	for _, batch := range batches {
		var session []memo.Message
		for _, turn := range batch.Turns {
			for _, msg := range turn {
				if msg.Anchor != "" {
					at, err := time.Parse("January-2-2006", msg.Anchor)
					if err != nil {
						return nil, err
					}
					date = at
				}
				text := msg.Content
				if msg.Index != "" {
					text = strings.TrimSuffix(text, " ->-> "+msg.Index)
				}
				if strings.TrimSpace(text) == "" {
					continue
				}
				session = append(session, memo.Message{ID: strconv.Itoa(position), At: date.Add(time.Duration(position)), Speaker: msg.Role, Text: text})
				position++
			}
		}
		if len(session) > 0 {
			sessions = append(sessions, session)
		}
	}
	return sessions, nil
}
