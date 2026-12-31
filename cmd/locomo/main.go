// Command locomo measures episode evidence retrieval on the public LoCoMo dataset.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"hash/fnv"
	"iter"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/kelindar/memo"
	"github.com/kelindar/memo/cmd/locomo/internal/episodes"
	"github.com/kelindar/s3"
	"github.com/kelindar/s3/aws"
	"github.com/kelindar/s3/mock"
	"github.com/kelindar/table"
	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"
)

const model = "openai/gpt-6-luna"
const terra = "openai/gpt-6.1-terra"
const nano = "mistralai/mistral-5-nano"
const dims = 4096
const budget = 4096

var luna = regexp.MustCompile("^" + model + "(-[0-9]{4}-[0-9]{2}-[0-9]{2})?$")

type router struct {
	benchOutput                                  string
	preserveCalls, candidates, restored, refused int
	preserveCost                                 float64
	lunaFlex                                     bool
	terraCalls                                   int
	terraCost                                    float64
	openAI                                       string
	compare                                      bool
	blocked                                      bool
	limit, charged                               int64 // nanodollars, including outstanding and uncertain requests
	nanoCalls                                    int
	nanoCost                                     float64
	prompts                                      singleflight.Group
	batches, tokens                              int
	embeddingCost                                float64
	mu                                           sync.Mutex
	key                                          string
	calls                                        int
	cost                                         float64
}

func (r *router) generate(ctx context.Context, prompt string) (string, error) {
	return r.chat(ctx, model, prompt)
}

func cachePath(model, prompt string) string {
	return filepath.Join(".locomo", fmt.Sprintf("%x.json", sha256.Sum256([]byte(model+"\n"+prompt))))
}

func (r *router) chat(ctx context.Context, model, prompt string) (string, error) {
	path := cachePath(model, prompt)
	// LoCoMo repeats some questions within a history. Share one response even
	// when two workers reach the same uncached prompt at the same time.
	value, err, _ := r.prompts.Do(path, func() (any, error) { return r.complete(ctx, model, prompt, path) })
	if err != nil {
		return "", err
	}
	return value.(string), nil
}

func (r *router) complete(ctx context.Context, id, prompt, path string) (string, error) {
	if data, err := readResponse(path); err == nil {
		return string(data), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	direct := (id == model || id == terra) && r.openAI != ""
	if id == terra && !direct {
		return "", errors.New("Terra requires OPENAI")
	}
	if !direct && r.key == "" {
		return "", errors.New("uncached prompt requires OPENROUTER in environment or .env")
	}
	maxTokens := 4096
	if strings.Contains(prompt, aggregateRule) && r.limit < 10_000_000 {
		maxTokens = 3072
	}
	if strings.HasPrefix(prompt, relationPrompt) {
		maxTokens = 6144
	}
	if r.compare && (strings.HasPrefix(prompt, reader) || strings.HasPrefix(prompt, rubric) || strings.HasPrefix(prompt, ranking)) {
		maxTokens = 1024
	}
	price := lunaRates
	if id == nano {
		// Routing can compare the pre-discount rate.
		price = rates{90, 250}
	}
	params := map[string]any{
		"model":           id,
		"messages":        []map[string]string{{"role": "user", "content": prompt}},
		"response_format": map[string]string{"type": "json_object"},
	}
	endpoint := "chat/completions"
	if direct {
		endpoint = "openai"
		params["model"] = strings.TrimPrefix(id, "openai/")
		params["service_tier"] = "default"
		if id == model && r.lunaFlex {
			price = lunaFlexRates
			if strings.HasPrefix(prompt, reasonPrompt) {
				params["reasoning_effort"] = "high"
				maxTokens = 8192
			}
			if strings.HasPrefix(prompt, rewritePrompt) || strings.HasPrefix(prompt, condensePrompt) || strings.HasPrefix(prompt, episodeMemoryPrompt) {
				params["reasoning_effort"] = "low"
				maxTokens = 6144
			}
			params["service_tier"] = "flex"
		}
		if id == terra {
			price = terraFlex
			maxTokens = 1536
			params["service_tier"] = "flex"
			params["reasoning_effort"] = "low"
		}
		params["max_completion_tokens"] = maxTokens
	} else {
		params["provider"] = price.provider()
		params["max_tokens"] = maxTokens
	}
	body, err := json.Marshal(params)
	if err != nil {
		return "", err
	}
	if direct && len(body) > 64000 {
		return "", errors.New("direct OpenAI request exceeds short-context budget guard")
	}
	result := completion{price: price}
	if err := r.post(ctx, endpoint, body, &result, price.reserve(len(body), maxTokens), &result.Usage.Cost); err != nil {
		return "", err
	}
	r.mu.Lock()
	if id == terra {
		r.terraCalls++
		r.terraCost += *result.Usage.Cost
	} else if id == nano {
		r.nanoCalls++
		r.nanoCost += *result.Usage.Cost
	} else {
		r.calls++
		r.cost += *result.Usage.Cost
	}
	r.mu.Unlock()
	if direct {
		result.Model = "openai/" + result.Model
	}
	if !(strings.EqualFold(result.Model, id) || id == model && luna.MatchString(result.Model) || id == terra && strings.HasPrefix(result.Model, terra+"-")) || len(result.Choices) == 0 {
		return "", fmt.Errorf("unexpected response for %q", result.Model)
	}
	out := result.Choices[0].Message.Content
	if json.Valid([]byte(out)) {
		if err := writeResponse(path, []byte(out)); err != nil {
			return "", err
		}
	}
	return out, nil
}

// Rates are nanodollars per token. Enforce matching routing limits in USD per million.
type rates struct{ input, output int64 }

var lunaRates = rates{100, 500}

var lunaFlexRates = rates{50, 250}
var terraFlex = rates{500, 2500}

type completion struct {
	price   rates
	Tier    string `json:"service_tier"`
	Model   string
	Choices []struct{ Message struct{ Content string } }
	Usage   struct {
		Cost   *float64
		Input  int64 `json:"prompt_tokens"`
		Output int64 `json:"completion_tokens"`
	}
}

func (p rates) provider() any {
	return map[string]any{"max_price": map[string]float64{"prompt": float64(p.input) / 1000, "completion": float64(p.output) / 1000, "request": 0}}
}

func (p rates) reserve(bytes, output int) int64 {
	// One token per encoded byte plus framing overhead, and the entire output allowance.
	return (int64(bytes)+1024)*p.input + int64(output)*p.output
}

func (r *router) post(ctx context.Context, endpoint string, body []byte, result any, reserve int64, cost **float64) error {
	var err error
	var delay time.Duration
	for attempt := range 5 {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(max(delay, time.Second<<attempt)):
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		r.mu.Lock()
		if r.blocked || reserve <= 0 || reserve > r.limit-r.charged {
			r.mu.Unlock()
			return fmt.Errorf("budget $%.6f cannot cover next %s request", float64(r.limit)/1e9, endpoint)
		}
		r.charged += reserve
		r.mu.Unlock()
		// A failed attempt may still be billed. Keep its reservation on retry.
		*cost = nil
		err = r.request(ctx, endpoint, body, result)
		var unavailable *flexUnavailable
		if errors.As(err, &unavailable) {
			// OpenAI explicitly exempts flex_unavailable from billing.
			r.mu.Lock()
			r.charged -= reserve
			r.mu.Unlock()
			if unavailable.stop {
				return err
			}
			delay = unavailable.wait
			continue
		}
		if err != nil && endpoint == "openai" {
			log.Printf("OpenAI request failed, reservation retained: %v", err)
		}
		if errors.Is(err, errRejected) {
			return err
		}
		if err == nil {
			if *cost == nil || **cost < 0 || **cost > float64(reserve)/1e9 {
				r.mu.Lock()
				r.blocked = true
				r.mu.Unlock()
				return errors.New("missing or unexpected cost, stopping run")
			}
			r.mu.Lock()
			r.charged -= reserve - int64(math.Ceil(**cost*1e9))
			r.mu.Unlock()
			return nil
		}
	}
	return err
}

type flexUnavailable struct {
	wait time.Duration
	stop bool
}

func (*flexUnavailable) Error() string { return "OpenAI Flex capacity unavailable" }

func retryDelay(h http.Header) time.Duration {
	if ms, err := strconv.Atoi(h.Get("retry-after-ms")); err == nil && ms > 0 {
		return time.Duration(ms) * time.Millisecond
	}
	if sec, err := strconv.Atoi(h.Get("Retry-After")); err == nil && sec > 0 {
		return time.Duration(sec) * time.Second
	}
	if at, err := http.ParseTime(h.Get("Retry-After")); err == nil {
		return max(0, time.Until(at))
	}
	return 0
}

var errRejected = errors.New("request rejected")

func (r *router) request(ctx context.Context, endpoint string, body []byte, result any) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	url, key := "https://openrouter.ai/api/v1/"+endpoint, r.key
	if endpoint == "openai" {
		url, key = "https://api.openai.com/v1/chat/completions", r.openAI
	}
	if endpoint == "decisions" {
		url, key = "https://api.openai.com/v1/decisions", r.openAI
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if endpoint == "openai" && resp.StatusCode == http.StatusTooManyRequests {
		var failure struct{ Error struct{ Code string } }
		_ = json.NewDecoder(resp.Body).Decode(&failure)
		if failure.Error.Code == "flex_unavailable" {
			return &flexUnavailable{wait: retryDelay(resp.Header), stop: resp.Header.Get("x-should-retry") == "false"}
		}
		return fmt.Errorf("%w: OpenAI 429 %s", errRejected, failure.Error.Code)
	}
	if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != 429 && resp.StatusCode != 408 {
		var failure struct{ Error struct{ Message string } }
		_ = json.NewDecoder(resp.Body).Decode(&failure)
		return fmt.Errorf("%w: %s %s", errRejected, resp.Status, failure.Error.Message)
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s: %s", endpoint, resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
		return err
	}
	if endpoint == "decisions" {
		d := result.(*decision)
		if d.Usage.Input <= 0 {
			return fmt.Errorf("%w: missing decision usage", errRejected)
		}
		cost := float64(lunaRates.input*d.Usage.Input) / 1e9
		d.Cost = &cost
	}
	if endpoint == "openai" {
		// Charge the selected short-context rates even for cached input and credits.
		c, ok := result.(*completion)
		if !ok || c.Usage.Input <= 0 || c.Usage.Output <= 0 {
			return fmt.Errorf("%w: missing token counts", errRejected)
		}
		if (c.price == terraFlex || c.price == lunaFlexRates) && c.Tier != "flex" {
			return fmt.Errorf("%w: unexpected Flex tier %q", errRejected, c.Tier)
		}
		cost := float64(c.price.input*c.Usage.Input+c.price.output*c.Usage.Output) / 1e9
		c.Usage.Cost = &cost
	}
	return nil
}

// Feature hashing is a lexical baseline and makes no embedding API calls.
func embed(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, text := range texts {
		v := make([]float32, dims)
		for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			h := fnv.New32a()
			h.Write([]byte(word))
			v[h.Sum32()%dims]++
		}
		out[i] = v
	}
	return out, ctx.Err()
}

type question struct {
	Question string
	Tools    json.RawMessage
	Answer   any
	Evidence []string
	Category int
}
type sample struct {
	ID           string `json:"sample_id"`
	Conversation map[string]json.RawMessage
	Actions      map[string]string
	QA           []question
}

func (s sample) messages(session int) ([]memo.Message, error) {
	return s.transcript(session, false)
}

func (s sample) transcript(session int, captions bool) ([]memo.Message, error) {
	key := fmt.Sprintf("session_%d", session)
	var date string
	if err := json.Unmarshal(s.Conversation[key+"_date_time"], &date); err != nil {
		return nil, err
	}
	at, err := time.Parse("3:04 pm on 2 January, 2006", date)
	if err != nil {
		return nil, err
	}
	var turns []struct {
		ID            string `json:"dia_id"`
		Caption       string `json:"blip_caption"`
		Speaker, Text string
	}
	if err := json.Unmarshal(s.Conversation[key], &turns); err != nil {
		return nil, err
	}
	var messages []memo.Message
	for i, t := range turns {
		if caption := strings.TrimSpace(t.Caption); captions && caption != "" {
			t.Text += " [Image caption: " + caption + "]"
		}
		messages = append(messages, memo.Message{ID: t.ID, At: at.Add(time.Duration(i) * time.Nanosecond), Speaker: t.Speaker, Text: t.Text})
	}
	return messages, nil
}

var evidenceID = regexp.MustCompile(`D[0-9]+:[0-9]+`)

func (q question) labels(known map[string]bool) []string {
	if q.Category == 5 {
		return nil
	}
	var ids []string
	for _, label := range q.Evidence {
		if strings.Trim(evidenceID.ReplaceAllString(label, ""), " ;,") != "" {
			return nil
		}
		for _, id := range evidenceID.FindAllString(label, -1) {
			if !known[id] {
				return nil
			}
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

type metrics struct {
	questions, skipped int
	recall             [3]float64
	rr                 float64
	latency            time.Duration
	coverage           float64
}

func (m *metrics) score(expected []string, hits [][]string) {
	if len(expected) == 0 {
		m.skipped++
		return
	}
	m.questions++
	seen := map[string]bool{}
	for i := range 10 {
		before := len(seen)
		if i < len(hits) {
			for _, id := range hits[i] {
				if slices.Contains(expected, id) {
					seen[id] = true
				}
			}
		}
		if before == 0 && len(seen) > 0 {
			m.rr += 1 / float64(i+1)
		}
		for j, k := range []int{1, 5, 10} {
			if i+1 == k {
				m.recall[j] += float64(len(seen)) / float64(len(expected))
			}
		}
	}
}

func (m metrics) String() string {
	n := float64(max(1, m.questions))
	if m.questions == 0 {
		return fmt.Sprintf("no scored questions, skipped=%d", m.skipped)
	}
	return fmt.Sprintf("scored=%d skipped=%d R@1=%.3f R@5=%.3f R@10=%.3f MRR@10=%.3f R@4KiB=%.3f mean=%v",
		m.questions, m.skipped, m.recall[0]/n, m.recall[1]/n, m.recall[2]/n, m.rr/n, m.coverage/n, m.latency/time.Duration(m.questions))
}

type embedder = memo.EmbedBatchFunc

func content(page []memo.Message) string {
	var text strings.Builder
	for _, msg := range page {
		fmt.Fprintf(&text, "%s: %s\n", msg.Speaker, msg.Text)
	}
	return text.String()
}

func index(ctx context.Context, t *table.Table, page []memo.Message, v []float32) error {
	var ids []string
	for _, msg := range page {
		ids = append(ids, msg.ID)
	}
	_, receipt := t.Write(ctx, ids[0], func(row *table.Row) error {
		if err := row.Set("content", content(page)); err != nil {
			return err
		}
		if err := row.Set("sources", ids); err != nil {
			return err
		}
		return row.Set("embedding", v)
	})
	return receipt.Wait()
}

func find(ctx context.Context, t *table.Table, query string, embed embedder) iter.Seq2[memo.Episode, error] {
	return func(yield func(memo.Episode, error) bool) {
		v, err := embed(ctx, []string{query})
		if err != nil {
			yield(memo.Episode{}, err)
			return
		}
		for match, err := range t.Find(ctx, "embedding", v[0]) {
			if err != nil {
				yield(memo.Episode{}, err)
				return
			}
			ids, ok := match.Row.Get[[]string]("sources")
			text, _ := match.Row.Get[string]("content")
			if !ok || text == "" {
				yield(memo.Episode{}, errors.New("incomplete baseline row"))
				return
			}
			if !yield(memo.Episode{Narrative: text, Sources: ids}, nil) {
				return
			}
		}
	}
}

// Compare the same prefix under both rank and byte limits. A large chunk can
// contain many more labeled turns than a short episode at the same rank.
func (m *metrics) measure(ids []string, results iter.Seq2[memo.Episode, error]) error {
	var hits [][]string
	remaining := budget
	covered := map[string]bool{}
	for e, err := range results {
		if err != nil {
			return err
		}
		if len(hits) < 10 {
			hits = append(hits, e.Sources)
		}
		remaining -= len(e.Narrative)
		if e.Cue != "" {
			remaining -= len(e.Cue) + 1
		}
		if remaining >= 0 {
			for _, id := range e.Sources {
				if slices.Contains(ids, id) {
					covered[id] = true
				}
			}
		}
		if remaining <= 0 && len(hits) == 10 {
			break
		}
	}
	m.coverage += float64(len(covered)) / float64(len(ids))
	m.score(ids, hits)
	return nil
}

// Tool traces can produce invalid partitions even after the model's retry.
// Split only failed partitions, before any group in this page was persisted.
func recordPage(ctx context.Context, b *episodes.Bank, stream string, page []memo.Message) error {
	err := b.Record(ctx, stream, page)
	if err == nil || len(page) < 2 || !strings.HasPrefix(err.Error(), "memo: partition: memo: invalid model response") {
		return err
	}
	mid := len(page) / 2
	if err := recordPage(ctx, b, stream, page[:mid]); err != nil {
		return err
	}
	return recordPage(ctx, b, stream, page[mid:])
}

func (r *router) evaluate(ctx context.Context, s sample, b *episodes.Bank, baseline *table.Table, size int, m *metrics, embed embedder, prefix, prepare string, kib int, trial *trial) error {
	known := map[string]bool{}
	dates := map[string]string{}
	var transcript strings.Builder
	var pages [][]memo.Message
	var texts []string
	facts := map[string]string{}
	if prepare == "combined" && s.Actions == nil {
		return errors.New("missing action records, regenerate with actions.py")
	}
	for session := 1; s.Conversation[fmt.Sprintf("session_%d", session)] != nil; session++ {
		messages, err := s.messages(session)
		if err != nil {
			return err
		}
		if len(messages) == 0 {
			continue
		}
		for _, msg := range messages {
			known[msg.ID] = true
			dates[msg.ID] = msg.At.Format(time.DateOnly)
		}
		fmt.Fprintf(&transcript, "[%s]\n%s", dates[messages[0].ID], content(messages))
		if prepare == "full" {
			continue
		}
		if prepare == "combined" {
			// Keep the tool result's ID and time so overlapping hits share one slot.
			for _, msg := range messages {
				if action, ok := s.Actions[msg.ID]; ok {
					msg.Speaker, msg.Text = "action", action
					pages = append(pages, []memo.Message{msg})
				}
			}
		}
		if prepare == "distilled" {
			for page := range slices.Chunk(messages, 20) {
				lines, err := r.pageNotes(ctx, page, factPrompt)
				if err != nil {
					return err
				}
				for i, msg := range page {
					facts[msg.ID] = strings.TrimSpace(lines[i+1])
				}
			}
		}
		if prepare == "contextual" {
			enriched, err := r.contextualize(ctx, messages)
			if err != nil {
				return fmt.Errorf("session %d: %w", session, err)
			}
			texts = append(texts, enriched...)
		}
		if prepare == "hybrid" || fused(prepare) {
			for i := range messages {
				pages = append(pages, messages[i:i+1])
			}
		}
		for page := range slices.Chunk(messages, size) {
			if b == nil {
				pages = append(pages, page)
			} else {
				err = recordPage(ctx, b, s.ID, page)
			}
			if err != nil {
				return fmt.Errorf("session %d: %w", session, err)
			}
		}
	}
	if baseline != nil {
		if texts == nil {
			for _, page := range pages {
				texts = append(texts, content(page))
			}
		}
		vectors, err := embed(ctx, texts)
		if err != nil {
			return err
		}
		for i, page := range pages {
			if err := index(ctx, baseline, page, vectors[i]); err != nil {
				return err
			}
		}
	}
	if trial != nil {
		return trial.score(ctx, s, b, dates)
	}
	if prepare != "" {
		return r.prepareQA(ctx, s, prepare, b, baseline, embed, dates, transcript.String(), kib, pages, facts)
	}
	if prefix != "" {
		var queries []string
		for _, q := range s.QA {
			if len(q.labels(known)) > 0 {
				queries = append(queries, prefix+q.Question)
			}
		}
		if _, err := embed(ctx, queries); err != nil {
			return err
		}
	}
	for _, q := range s.QA {
		ids := q.labels(known)
		if len(ids) == 0 {
			m.skipped++
			continue
		}
		start := time.Now()
		var results iter.Seq2[memo.Episode, error]
		if baseline != nil {
			results = find(ctx, baseline, prefix+q.Question, embed)
		} else {
			results = b.Recall(ctx, prefix+q.Question)
		}
		if err := m.measure(ids, results); err != nil {
			return err
		}
		m.latency += time.Since(start)
	}
	return nil
}

func run(ctx context.Context, r *router) error {
	count := flag.Int("n", -1, "explicit conversation count for legacy runs, 0 for all")
	spend := flag.Float64("budget", 0.10, "USD cap for the run (0 for offline, maximum 0.10)")
	tryNano := flag.Bool("nano", false, "try Mistral 5 Nano as reader on the 100-question sample")
	compare := flag.Bool("compare", false, "compare retrieval changes on the same 100 Memo questions")
	windows := flag.Bool("windows", false, "compare 4, 8, 16 KiB and adaptive recall on 100 Memo questions")
	rerank := flag.Bool("rerank", false, "compare Luna reranking with vector order at 4 KiB on 100 Memo questions")
	packing := flag.Bool("packing", false, "compare date resolution and chronological packing at 4 KiB")
	compose := flag.Bool("compose", false, "compare query-aware context against cached Memo answers")
	facts := flag.Bool("facts", false, "test factual episode generation against cached Memo answers or with -n for retrieval")
	direct := flag.Bool("openai", false, "use OPENAI for Luna calls, keeping Qwen on OpenRouter")
	mode := flag.String("mode", "episodes", "turns, chunks, episodes, full, sources, hybrid, fusion, distilled, focused, contextual, notes, structured, combined, rerank or none")
	decisions := flag.Bool("decisions", false, "route questions or review saved answers with Luna Decisions")
	kib := flag.Int("kib", 0, "controlled QA window in KiB (4, 8, 16, 36)")
	semantic := flag.Bool("qwen", false, "use Qwen3 Embedding 8B via OpenRouter")
	prepare := flag.Bool("prepare", false, "save dated Qwen contexts for answer evaluation")
	read := flag.Bool("read", false, "answer each question independently from prepared contexts")
	grade := flag.Bool("judge", false, "grade the five saved answer sets, or one method with -kib or -mode sources")
	limit := flag.Int("limit", 0, "questions per history for -read, -compose or -facts (10 by default for experiments)")
	dataset := flag.String("dataset", "locomo", "locomo, oracle, convo, actions longmemeval or precision")
	only := flag.String("only", "", "comma-separated history IDs for a QA subset")
	variants := []string{"lang-build", "probe-langbase", "probe-neutral", "probe-uax", "probe-spread", "probe-simple", "probe-gate-question", "probe-gate-notes", "probe-gate-evidence", "probe-calendar", "probe-prepare", "probe-prompt", "probe-route", "probe-retry", "probe-select", "probe-pair", "probe-terra", "probe-cross", "probe-dialogue", "probe-mmr", "probe-time", "probe-extract", "probe-fan", "library", "memori-facts", "memori-context", "memori-full", "memori-chunks", "control", "speaker", "lexical", "dates", "both", "multihop", "captions", "factvectors", "entities", "relations", "diversify", "aggregate", "second", "atomic", "consolidated", "episode-memory", "fact-only", "raw-only", "raw-lexical", "raw-neighbors", "raw-both", "raw-chunks", "raw-fused", "raw-speaker", "raw-context", "raw-extract", "raw-route", "raw-combined", "raw-pack-selective", "raw-pack-sentences", "raw-pack-pairs", "raw-pack-simple", "raw-pack-duo", "raw-pack-all", "raw-next-pool", "raw-next-reader", "raw-next-adaptive", "raw-next-expand", "raw-next-all", "raw-next-window", "raw-next-caption", "raw-next-synthesis", "raw-next-joint", "raw-next-preserve", "raw-next-plan-expand", "raw-next-plan-split", "raw-next-plan-dates", "raw-next-plan-recall", "raw-next-plan-all", "raw-next-sentence-rank", "raw-next-sentence-excerpt", "raw-next-sentence-both", "raw-next-sentence-gate", "raw-next-unit-sentence", "raw-next-unit-logical", "raw-next-unit-filter", "raw-next-unit-select", "raw-next-unit-dual", "raw-next-unit-decide", "raw-next-unit-adjacent", "raw-next-unit-centroid", "raw-next-unit-adaptive", "raw-next-unit-retain", "raw-next-unit-message", "raw-next-unit-late", "raw-next-unit-spans", "raw-next-unit-partition", "raw-next-unit-window", "raw-next-unit-derived", "raw-next-unit-long", "raw-next-unit-small", "raw-next-unit-derived-small", "raw-next-unit-q4-256", "raw-next-unit-q8-256", "raw-next-unit-q4-512", "raw-next-unit-q8-512", "raw-next-unit-q4-m1024", "raw-next-unit-q4-m2048", "raw-next-unit-q4-m4096"}
	trialBatch := flag.Int("trial-batch", -1, "full focus trial: 1-5 (1-10 for Memori and vector width trials, 1-20 for raw-next-preserve, 1-24 for assoc-label) for disjoint batches or 0 for all questions from cache")
	retryTrials := []string{"structured-retry", "retry-completeness", "retry-complement", "retry-aggregate", "retry-combined", "retry-preserve", "retry-facets", "retry-fusion", "retry-volume", "retry-reason", "retry-check", "retry-anchor", "retry-panel", "retry-ground", "retry-count", "retry-match", "retry-cascade", "retry-route", "retry-adaptive"}
	experiment := flag.String("focus-trial", "", "paired 8 KiB trial: "+strings.Join(variants, ", ")+", "+strings.Join(retryTrials, ", "))
	challenge := flag.String("challenge", "", "run a diagnostic: oracle, oracle-multihop, adjacent, terra, audit, turns, sentences, semantic, parent, reader, probes, localize, compact, validation")
	language := flag.String("language", "", "language trial fixture: en, zh or mlqa")
	out := flag.String("bench-output", "", "write structured trial scores separately from control fixtures")
	flag.Parse()
	r.benchOutput = *out
	if *dataset == "packets" || *dataset == "vectors" || *dataset == "precision" || *dataset == "precision-plain" || *dataset == "supportbench" {
		if !(*spend >= 0 && *spend < .1) || *kib != 8 {
			return errors.New("retrieval benchmarks require -kib 8 and -budget below .10")
		}
		r.limit = int64(*spend * 1e9)
		if *dataset == "packets" {
			return r.readFrozenPackets(ctx, *out)
		}
		if *dataset == "vectors" {
			return r.fillEmbeddings(ctx, *out)
		}
		if *dataset == "supportbench" {
			return r.support(ctx, *trialBatch)
		}
		return r.precision(ctx, *dataset == "precision-plain", *read)
	}
	if slices.Contains(retryTrials, *experiment) {
		if !*read || !*direct || *kib != 8 || !(*spend >= 0 && *spend < .10) {
			return errors.New("use -read -openai -kib 8 and a budget below $0.10")
		}
		r.limit = int64(*spend * 1e9)
		return r.structuredRetry(ctx, *dataset, *trialBatch, *experiment, *out)
	}
	if *dataset == "longmemeval" {
		if !(*spend >= 0 && *spend <= 0.10) || *kib != 8 || *prepare == *read || *trialBatch < 0 || (*read && !*direct) {
			return errors.New("use -kib 8 -trial-batch N -budget 0..0.10 and either -prepare or -read -openai")
		}
		r.limit = int64(*spend * 1e9)
		return r.longMemEval(ctx, *trialBatch, *prepare)
	}
	variants = append(variants, "assoc-vet", "assoc-diverse", "assoc-label", "assoc-build", "assoc-prune", "assoc-retain", "probe-retain", "probe-pruned", "probe-type", "probe-density", "probe-protodensity", "probe-guarded", "probe-aware", "probe-synthetic", "probe-prototype", "probe-semantic", "probe-adjacency", "probe-activation", "probe-typed", "probe-combined")
	languageTrial := slices.Contains([]string{"lang-build", "probe-langbase", "probe-neutral", "probe-uax", "probe-spread", "probe-simple"}, *experiment)
	if languageTrial != (*language != "") || languageTrial && !slices.Contains([]string{"en", "zh", "mlqa"}, *language) {
		return errors.New("language trials require -language en, zh or mlqa")
	}

	if *trialBatch < -1 || *trialBatch > trialBatches(*experiment) || (*trialBatch >= 0 && (*experiment == "" || *limit != 0 || (*trialBatch == 0 && *spend != 0))) {
		return fmt.Errorf("use -trial-batch 1..%d with -focus-trial and no -limit, or batch 0 with -budget 0", trialBatches(*experiment))
	}
	if *challenge != "" && (!slices.Contains([]string{"oracle", "oracle-multihop", "adjacent", "terra", "audit", "turns", "sentences", "semantic", "parent", "reader", "probes", "localize", "compact", "validation"}, *challenge) || *experiment != "" || *mode != "focused" || *kib != 8 || !*read || !*direct || *dataset != "locomo" || *decisions || *limit != 0 || *count != 0 || *only != "" || *spend >= .1) {
		return errors.New("use -challenge with -mode focused -kib 8 -read -openai -n 0 and budget below $0.10")
	}
	if *experiment != "" && (!slices.Contains(variants, *experiment) || *mode != "focused" || *kib != 8 || !*read || !*direct || *dataset != "locomo" || *decisions || (*limit != 0 && *limit < 10) || *count != 0 || *only != "" || *spend >= 0.10) {
		return fmt.Errorf("use -focus-trial %s -mode focused -kib 8 -read -openai -n 0 with budget below $0.10", strings.Join(variants, "|"))
	}
	if *direct {
		r.openAI = credential("OPENAI")
		if r.openAI == "" && *spend > 0 {
			return errors.New("-openai requires OPENAI in environment or .env")
		}
	}
	if *kib != 0 && !*decisions {
		if !slices.Contains([]int{4, 8, 16, 36}, *kib) || !slices.Contains([]string{"episodes", "sources", "turns", "hybrid", "fusion", "distilled", "focused", "contextual", "notes", "structured", "combined", "rerank", "none"}, *mode) || !(*prepare || *read || *grade) {
			return errors.New("-kib requires 4, 8, 16 or 36 and a supported QA phase")
		}
		if !*direct && *spend > 0 {
			return errors.New("use -openai for controlled QA runs")
		}
	}
	if *mode == "notes" && (*dataset != "locomo" || *prepare || *kib == 0 || !(*read || *grade)) {
		return errors.New("notes reads prepared fusion contexts with -kib and -read or -judge")
	}
	if *mode == "none" && (*dataset != "actions" || !*read) {
		return errors.New("none requires -dataset actions -read")
	}
	if (*mode == "rerank" || *mode == "structured" || *mode == "combined") && (*dataset != "actions" || !*direct) {
		return fmt.Errorf("%s requires -dataset actions and -openai", *mode)
	}
	if *dataset == "actions" && (*kib == 0 || *grade || *decisions) {
		return errors.New("actions requires -kib with -prepare or -read; score with actions.py")
	}
	r.compare = *compare || *facts || *compose || *windows || *rerank || *packing || *mode == "sources" || *kib != 0
	if !(*spend >= 0 && *spend <= 0.10) {
		return errors.New("budget must be between $0 and $0.10")
	}
	r.limit = int64(*spend * 1e9)
	dev := *count == -1 && !*prepare && !*grade && !*read && !*decisions && *dataset == "locomo" && *mode == "episodes"
	if *packing && (!dev || *facts || *compose || *compare || *tryNano || *windows || *rerank) {
		return errors.New("-packing requires the default Luna sample without other experiments")
	}
	if *rerank && (!dev || *facts || *compose || *compare || *tryNano || *windows) {
		return errors.New("-rerank requires the default Luna sample without other experiments")
	}
	if *windows && (!dev || *facts || *compose || *compare || *tryNano) {
		return errors.New("-windows requires the default Luna sample without other experiments")
	}
	if *compose && (!dev || *facts || *compare || *tryNano) {
		return errors.New("-compose requires LoCoMo episodes without other experiments")
	}
	if *facts && (*mode != "episodes" || *dataset != "locomo" || *prepare || *read || *grade || *compare || *tryNano) {
		return errors.New("-facts requires LoCoMo episodes without other experiments")
	}
	if *compare && (!dev || *tryNano) {
		return errors.New("-compare requires the default Luna sample")
	}
	if *tryNano && !dev {
		return errors.New("-nano requires the 100-question benchmark")
	}
	if *count == -1 {
		*count = 1
		if dev {
			*count = 0
			*semantic = true
		}
	}
	if *decisions {
		packing := (*mode == "focused" || *mode == "consensus" || *mode == "sentences") && *kib == 8 && *spend < 0.10
		legacy := slices.Contains([]int{0, 4, 8, 16}, *kib) && slices.Contains([]string{"episodes", "sources", "turns"}, *mode)
		if !*direct || *prepare || *read || *grade || *facts || *dataset != "locomo" || (!packing && !legacy) {
			return errors.New("-decisions requires -openai and runs separately from QA")
		}
	} else if *mode == "sources" && !*prepare && !*read && !*grade {
		return errors.New("sources requires -prepare, -read or -judge")
	} else if *kib == 0 && *mode != "sources" && !slices.Contains(methods, *mode) {
		return errors.New("invalid mode")
	}
	if (*grade && (*prepare || *read)) || (*prepare && *read) {
		return errors.New("choose one QA phase")
	}
	if *limit < 0 || (*limit > 0 && !*read && !(dev && (*facts || *compose) && *limit >= 10)) {
		return errors.New("use -limit with -read or at least 10 for -facts or -compose answer scoring")
	}
	if *dataset != "locomo" && !*prepare && !*read && !*grade {
		return errors.New("pilot datasets require a QA phase")
	}
	path := "locomo10.json"
	switch *dataset {
	case "locomo":
	case "oracle", "convo", "actions":
		path = ".locomo/" + *dataset + "-pilot.json"
		if *mode == "structured" {
			path = ".locomo/structured-pilot.json"
		}
	default:
		return errors.New("unknown dataset")
	}
	if *language == "zh" || *language == "mlqa" {
		path = ".locomo/lang/" + *language + ".json"
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var samples []sample
	if err := json.Unmarshal(data, &samples); err != nil {
		return err
	}
	if *language != "" && *language != "en" {
		for i := range samples {
			samples[i].ID = *language + "-" + samples[i].ID
		}
	}
	if *only != "" {
		if !*prepare && !*read && !*grade && !*facts && !(*decisions && *mode == "sentences") {
			return errors.New("-only requires a QA phase or -facts")
		}
		ids := strings.Split(*only, ",")
		samples = slices.DeleteFunc(samples, func(s sample) bool { return !slices.Contains(ids, s.ID) })
		if len(samples) != len(ids) {
			return errors.New("unknown or repeated history ID")
		}
	}
	if *count < 0 || *count > len(samples) {
		return errors.New("invalid conversation count")
	}
	if *count > 0 {
		samples = samples[:*count]
	}
	if err := os.MkdirAll(".locomo", 0700); err != nil {
		return err
	}
	assocBuild := *experiment == "assoc-build" || *experiment == "assoc-prune" || *experiment == "assoc-retain"
	if assocBuild && (!*semantic || *trialBatch != 0) {
		return errors.New("association replay needs cached Qwen and batch 0")
	}
	if *experiment == "assoc-vet" || *experiment == "assoc-diverse" {
		return r.vetExamples(ctx, *trialBatch, *experiment == "assoc-diverse")
	}
	if *experiment == "assoc-label" && *trialBatch == 1 {
		if _, err := r.batch(ctx, kinds); err != nil {
			return err
		}
	}
	if *experiment == "assoc-label" {
		return r.assocLabels(ctx, samples, *trialBatch)
	}
	if *experiment == "probe-prepare" {
		if *spend != 0 || *trialBatch != 0 {
			return errors.New("probe preparation requires -budget 0 -trial-batch 0")
		}
	} else if strings.HasPrefix(*experiment, "probe-") {
		return r.probe(ctx, samples, *experiment, *trialBatch)
	}
	if *challenge != "" {
		return r.runChallenge(ctx, samples, *challenge)
	}
	if *decisions && *mode == "sentences" {
		for _, s := range samples {
			if _, err := r.indexSentences(ctx, s, true); err != nil {
				return err
			}
		}
		return nil
	}
	if *decisions {
		return routeQuestions(ctx, r, samples, *mode, *kib)
	}
	if *grade {
		if *mode == "sources" || *kib != 0 {
			name := qaName(*mode, *kib)
			return judge(ctx, r, samples, *dataset+"-"+name, []string{name})
		}
		if *only != "" {
			datasetName := *dataset + "-subset"
			return judge(ctx, r, samples, datasetName, methods)
		}
		if len(samples) == 0 {
			return errors.New("no samples")
		}
		return judge(ctx, r, samples, *dataset, methods)
	}
	if *read && (*mode != "focused" || *dataset == "actions") {
		if err := os.MkdirAll(".locomo/qa", 0700); err != nil {
			return err
		}
		return answer(ctx, r, samples, qaName(*mode, *kib), *limit)
	}
	if *prepare || *mode == "focused" {
		*semantic = true
		if err := os.MkdirAll(".locomo/qa", 0700); err != nil {
			return err
		}
	}
	server := mock.New("locomo", "us-east-1")
	defer server.Close()
	key := aws.DeriveKey(server.URL(), "access", "secret", "us-east-1", "s3")
	store, err := table.New("s3://locomo/test", table.WithBucket(s3.NewBucket(key, "locomo")), table.WithFlushInterval(time.Millisecond))
	if err != nil {
		return err
	}
	defer store.Close(ctx)
	var compact *table.Store
	var compactServer *mock.Server
	var counts, retained []int
	raw := strings.HasPrefix(*experiment, "raw-")
	consolidated := *experiment == "consolidated" || *experiment == "episode-memory" || *experiment == "fact-only"
	library := assocBuild || *experiment == "lang-build" || *experiment == "probe-prepare" || *experiment == "library" || strings.HasPrefix(*experiment, "memori-")
	r.lunaFlex = library || raw || consolidated || *experiment == "speaker"
	if raw {
		retained = make([]int, len(samples))
	} else if consolidated {
		compactServer = mock.New("compact", "us-east-1")
		defer compactServer.Close()
		compactKey := aws.DeriveKey(compactServer.URL(), "access", "secret", "us-east-1", "s3")
		compact, err = table.New("s3://compact/test", table.WithBucket(s3.NewBucket(compactKey, "compact")), table.WithFlushInterval(time.Millisecond))
		if err != nil {
			return err
		}
		defer compact.Close(ctx)
		counts = make([]int, len(samples))
		retained = make([]int, len(samples))
	}
	cfg := memo.Config{Generator: memo.GenerateFunc(r.generate), Dims: dims}
	if *facts {
		cfg.Generator = memo.GenerateFunc(func(ctx context.Context, prompt string) (string, error) {
			if strings.HasPrefix(prompt, factPrompt) {
				return r.generate(ctx, prompt)
			}
			return r.generate(ctx, factualPrompt+prompt)
		})
	}
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(20)
	if *experiment != "" {
		// Bound concurrent request reservations within the trial budget.
		group.SetLimit(3)
		if (*experiment == "episode-memory" || *experiment == "fact-only" || strings.HasPrefix(*experiment, "raw-")) && *spend >= .08 {
			group.SetLimit(5)
		}
		if *trialBatch >= 0 && (*spend == 0 || *spend >= .08) {
			group.SetLimit(10)
		}
		if compact != nil && *spend < 0.025 {
			group.SetLimit(1)
		}
		if *spend > 0 && *spend < 0.01 {
			group.SetLimit(1)
		}
	}
	if *experiment == "probe-prepare" {
		group.SetLimit(1)
	}
	if *dataset == "actions" {
		group.SetLimit(4)
	}
	trials := make([]trial, len(samples))
	if dev && *only == "" && len(samples) != 10 {
		return errors.New("expected ten LoCoMo conversations")
	}
	if dev && (*facts || *compose) {
		for i, s := range samples {
			trials[i].compose = *compose
			trials[i].questions = max(10, *limit)
			if err := trials[i].loadControl(s); err != nil {
				return fmt.Errorf("%s: %w", s.ID, err)
			}
		}
	}
	results := make([]metrics, len(samples))
	verdicts := make([][]verdict, len(samples))
	for i, s := range samples {
		group.Go(func() error {
			cfg := cfg
			modelEmbed := embedder(embed)
			prefix := ""
			var warm map[string][]float32
			if *semantic {
				warm = make(map[string][]float32)
				modelEmbed = r.semantic(warm)
				if dev {
					trials[i].router, trials[i].cache = r, warm
					trials[i].nano, trials[i].compare = *tryNano, *compare
					trials[i].windows = *windows
					trials[i].rerank = *rerank
					trials[i].packing = *packing
				}
				prefix = instruction
			}
			cfg.Embedder = modelEmbed
			var err error
			task := ""
			if *prepare {
				task = *mode
			}
			var b *episodes.Bank
			var baseline *table.Table
			size := 20
			name := fmt.Sprintf("episodes%d", i)
			if library {
				verdicts[i], err = r.libraryTrial(ctx, s, store, name, warm, *experiment, *limit, *trialBatch)
				return err
			}
			if strings.HasPrefix(*experiment, "raw-") {
				var rows *table.Table
				var n int
				var units *unitIndex
				if strings.HasPrefix(*experiment, "raw-next-unit-") {
					units, err = r.buildUnits(ctx, s, store, name, modelEmbed, *experiment)
					if err == nil {
						rows, n = units.rows, len(units.groups)
					}
				} else {
					rows, n, err = rawMemories(ctx, s, store, name, modelEmbed, *experiment)
				}
				if err != nil {
					return err
				}
				retained[i] = n
				verdicts[i], err = r.focusTrial(ctx, s, rows, modelEmbed, *experiment, *limit, *trialBatch, units)
				return err
			}
			switch *mode {
			case "full":
				if !*prepare {
					return errors.New("full requires -prepare")
				}
			case "turns", "structured", "rerank", "chunks":
				if *mode != "chunks" {
					size = 1
				}
				baseline, err = store.Open(ctx, name, table.Schema{"embedding": fmt.Sprintf("VECTOR8(%d)", dims), "sources": "JSON", "content": "TEXT"})
			case "focused", "episodes", "sources", "hybrid", "fusion", "distilled", "contextual", "combined":
				b, err = episodes.Open(ctx, store, name, cfg)
				if err == nil && (*mode == "hybrid" || fused(*mode) || *mode == "combined") {
					baseline, err = store.Open(ctx, name+"turns", table.Schema{"embedding": fmt.Sprintf("VECTOR8(%d)", dims), "sources": "JSON", "content": "TEXT"})
				}
			default:
				return errors.New("invalid mode")
			}
			if err != nil {
				return err
			}
			if *mode == "focused" {
				if err := warmFocused(ctx, s, b, modelEmbed); err != nil {
					return err
				}
				if *experiment != "" {
					rows, err := store.Open(ctx, name, nil)
					if err != nil {
						return err
					}
					if compact != nil {
						switch *experiment {
						case "fact-only":
							rows, counts[i], retained[i], err = factMemories(ctx, rows, compact, name, modelEmbed)
						case "episode-memory":
							rows, counts[i], retained[i], err = r.episodeMemories(ctx, rows, compact, name, modelEmbed)
						default:
							rows, counts[i], err = r.consolidate(ctx, rows, compact, name, modelEmbed)
							retained[i] = 1
						}
						if err != nil {
							return fmt.Errorf("%s consolidation: %w", s.ID, err)
						}
					}
					verdicts[i], err = r.focusTrial(ctx, s, rows, modelEmbed, *experiment, *limit, *trialBatch, nil)
					return err
				}
				if err := focused(ctx, s, b, *kib, *limit, *read); err != nil {
					return fmt.Errorf("%s: %w", s.ID, err)
				}
				return nil
			}
			var test *trial
			if dev {
				test = &trials[i]
			}
			if err := r.evaluate(ctx, s, b, baseline, size, &results[i], modelEmbed, prefix, task, *kib, test); err != nil {
				return fmt.Errorf("%s: %w", s.ID, err)
			}
			if !*prepare && !dev {
				fmt.Printf("%s %s %s\n", *mode, s.ID, results[i])
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return err
	}
	if assocBuild {
		fmt.Printf("Table bytes=%d\n", storedBytes(server))
		return nil
	}
	if *experiment == "lang-build" || *experiment == "probe-prepare" {
		return nil
	}
	if *experiment != "" {
		if strings.HasPrefix(*experiment, "raw-") {
			total := 0
			for _, n := range retained {
				total += n
			}
			fmt.Printf("%s rows=%d stored=%d bytes\n", *experiment, total, storedBytes(server))
		} else if compact != nil {
			total, kept := 0, 0
			for i, n := range counts {
				total += n
				kept += retained[i]
			}
			fmt.Printf("baseline rows=%d stored=%d bytes; %s rows=%d stored=%d bytes\n", total, storedBytes(server), *experiment, kept, storedBytes(compactServer))
		}
		var correct, total, standard, standardCorrect int
		for _, history := range verdicts {
			for _, v := range history {
				total++
				if v.Correct[0] {
					correct++
				}
				if v.Category != 5 {
					standard++
					if v.Correct[0] {
						standardCorrect++
					}
				}
			}
		}
		fmt.Printf("%s 8 KiB: %d/%d (%.2f%%), standard %d/%d, adversarial %d/%d\n", *experiment, correct, total, 100*float64(correct)/float64(total), standardCorrect, standard, correct-standardCorrect, total-standard)
		return nil
	}
	if dev {
		return reportTrials(trials)
	}
	if len(samples) > 1 && !*prepare && !*read {
		var total metrics
		for _, m := range results {
			total.questions += m.questions
			total.skipped += m.skipped
			total.rr += m.rr
			for i, v := range m.recall {
				total.recall[i] += v
			}
			total.latency += m.latency
			total.coverage += m.coverage
		}
		fmt.Printf("%s total %s\n", *mode, total)
	}
	return nil
}
func credential(name string) string {
	if key := os.Getenv(name); key != "" {
		return key
	}
	data, _ := os.ReadFile(".env")
	for line := range strings.Lines(string(data)) {
		if v, ok := strings.CutPrefix(line, name+"="); ok {
			return strings.Trim(strings.TrimSpace(v), "'\"")
		}
	}
	return ""
}
func main() {
	db, err := openResponses()
	if err != nil {
		log.Fatal(err)
	}
	responses = db
	r := router{key: credential("OPENROUTER")}
	err = run(context.Background(), &r)
	err = errors.Join(err, db.Close())
	fmt.Printf("%s batches=%d tokens=%d cost=$%.8f\n", qwen, r.batches, r.tokens, r.embeddingCost)
	fmt.Printf("%s calls=%d cost=$%.6f\n", model, r.calls, r.cost)
	if r.terraCalls > 0 {
		fmt.Printf("%s flex calls=%d cost=$%.8f\n", terra, r.terraCalls, r.terraCost)
	}
	if r.nanoCalls > 0 {
		fmt.Printf("%s calls=%d cost=$%.6f\n", nano, r.nanoCalls, r.nanoCost)
	}
	if r.candidates > 0 {
		fmt.Printf("Preservation calls=%d cost=$%.9f candidates=%d restored=%d refused=%d\n", r.preserveCalls, r.preserveCost, r.candidates, r.restored, r.refused)
	}
	fmt.Printf("Accounted $%.9f / $%.9f\n", float64(r.charged)/1e9, float64(r.limit)/1e9)
	if err != nil {
		log.Fatal(err)
	}
}
