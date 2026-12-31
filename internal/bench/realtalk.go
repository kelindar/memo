package bench

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/kelindar/memo"
)

func realTalk(include func(string) bool, visit func(History) error) error {
	const root = ".locomo/realtalk"
	if err := checkRevision(root, "48b3ab884a34baf659243d3188df478dd401a70a", "data/Chat_*.json"); err != nil {
		return err
	}
	files, err := filepath.Glob(root + "/data/Chat_*.json")
	if err != nil {
		return err
	}
	if len(files) != 10 {
		return fmt.Errorf("expected 10 REALTALK chats, got %d", len(files))
	}
	for _, file := range files {
		var data map[string]json.RawMessage
		if err := readJSON(file, &data); err != nil {
			return err
		}
		h, err := realChat(strings.TrimSuffix(filepath.Base(file), ".json"), data, include)
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		if len(h.Cases) > 0 {
			if err := visit(h); err != nil {
				return err
			}
		}
	}
	return nil
}

func realChat(name string, data map[string]json.RawMessage, include func(string) bool) (History, error) {
	var h History
	var questions []struct {
		Question, Answer string
		Category         int
	}
	if err := json.Unmarshal(data["qa"], &questions); err != nil {
		return h, err
	}
	for i, q := range questions {
		id := name + "/" + strconv.Itoa(i)
		if q.Category < 1 || q.Category > 3 || q.Question == "" || q.Answer == "" {
			return h, fmt.Errorf("invalid probe %s", id)
		}
		if include(id) {
			h.Cases = append(h.Cases, Case{ID: id, Question: q.Question, Reference: q.Answer, Category: q.Category})
		}
	}
	for i := 1; i <= len(data); i++ {
		key := "session_" + strconv.Itoa(i)
		raw, ok := data[key]
		if !ok {
			continue
		}
		var turns []struct {
			ID      string `json:"dia_id"`
			Speaker string
			Text    string `json:"clean_text"`
			Caption string `json:"blip_caption"`
			Date    string `json:"date_time"`
		}
		if err := json.Unmarshal(raw, &turns); err != nil {
			return h, err
		}
		var session []memo.Message
		for _, t := range turns {
			at, err := time.Parse("02.01.2006, 15:04:05", t.Date)
			if err != nil {
				return h, err
			}
			if t.Caption != "" {
				t.Text += "\n[Image: " + t.Caption + "]"
			}
			session = append(session, memo.Message{ID: t.ID, Speaker: t.Speaker, At: at, Text: t.Text})
		}
		h.Messages = append(h.Messages, session)
	}
	if len(h.Messages) == 0 {
		return h, fmt.Errorf("missing sessions")
	}
	return h, nil
}

// REALTALK QATool.gpt_score, including its continuous grading scale.
const realJudge = `Given the question and its ground truth answer, evaluate the correctness of the model's prediction.

Question: %s
Ground truth: %s
Model's prediction: %s

Assign a score between 0 and 1, where 0 indicates the model's prediction is completely incorrect, and 1 indicates the model's prediction is completely correct.
Output in following JSON format:
{
    "score": <score>,
}
`
