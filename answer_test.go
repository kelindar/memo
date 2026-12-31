package memo

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kelindar/memo/internal/reader"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAnswerAt(t *testing.T) {
	ctx := t.Context()
	at := time.Date(2026, 1, 2, 0, 15, 0, 0, time.FixedZone("local", 9*3600))
	cfg := recordConfig()
	const question = "Где Анна?"
	const suffix = "\nQuestion from user on 2026-01-02: " + question
	const limit = 130
	calls := 0
	cfg.Generator = GenerateFunc(func(_ context.Context, prompt string) (string, error) {
		calls++
		switch calls {
		case 1, 2, 3:
			prefix := []string{reader.Read, reader.Reason, reader.Nearby}[calls-1]
			data, ok := strings.CutPrefix(prompt, prefix)
			require.True(t, ok)
			data, ok = strings.CutSuffix(data, suffix)
			require.True(t, ok)
			assert.LessOrEqual(t, len(data), limit)
			assert.Contains(t, data, "Анна")
			if calls == 3 {
				return `{"answer":"Иван в Риме"}`, nil
			}
			return `{"answer":"Неизвестно","abstain":true}`, nil
		case 4:
			assert.Equal(t, reader.Scope+`{"question":"Где Анна?","reply":"Иван в Риме"}`, prompt)
			return `{"matches":false}`, nil
		}
		return "", errors.New("unexpected call")
	})
	b := testBank(t, cfg)
	require.NoError(t, b.Record(ctx, "s", []Message{{ID: "1", Speaker: "Анна", Text: "Привет", At: at}, {ID: "2", Speaker: "Иван", Text: "Я в Риме", At: at}}))
	got, err := b.AnswerAt(ctx, question, at, limit)
	require.NoError(t, err)
	assert.Equal(t, "Неизвестно", got)
	assert.Equal(t, 4, calls)
}

func TestDatedReview(t *testing.T) {
	ctx := t.Context()
	at := time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC)
	const question = "Où habite Léa ?"
	const suffix = "\nQuestion from user on 2026-02-02: " + question
	const draft = `{"notes":["janvier: Lyon","février: Paris"],"answer":"Lyon","abstain":false}`
	const uncertain = `{"notes":["Léa habite Paris"],"answer":"Inconnu","abstain":true}`
	for _, tc := range []struct {
		name, first, review, want string
		limit                     int
	}{
		{"update", draft, `{"kind":"update","old":"Lyon","new":"Paris","correction":"Paris"}`, "Paris", len(draft)},
		{"unsupported", draft, `{"kind":"update","old":"Lyon","new":"Madrid","correction":"Madrid"}`, "Lyon", 8192},
		{"keep", draft, `{"kind":"keep"}`, "Lyon", 8192},
		{"oversize", draft, "", "Lyon", len(draft) - 1},
		{"retry", uncertain, `{"answer":"Paris"}`, "Paris", 8192},
		{"keep retry", uncertain, `{"answer":""}`, "Lyon", 8192},
		{"retry oversize", uncertain, "", "Lyon", len(uncertain)},
		{"legacy", `{"answer":"Lyon"}`, "", "Lyon", 8192},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := recordConfig()
			calls := 0
			cfg.Generator = GenerateFunc(func(_ context.Context, p string) (string, error) {
				calls++
				assert.True(t, strings.HasSuffix(p, suffix))
				switch {
				case calls == 1:
					assert.True(t, strings.HasPrefix(p, reader.Read))
					return tc.first, nil
				case strings.HasPrefix(p, reader.Reason):
					return draft, nil
				case tc.first == uncertain:
					assert.Equal(t, reader.Confirm+"First: "+uncertain+"\nSecond: \"Lyon\""+suffix, p)
				default:
					assert.Equal(t, reader.Update+draft+suffix, p)
				}
				return tc.review, nil
			})
			b := testBank(t, cfg)
			require.NoError(t, b.Record(ctx, "s", []Message{{ID: "1", Speaker: "Léa", Text: "Paris", At: at}}))
			got, err := b.AnswerAt(ctx, question, at, tc.limit)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
			wantCalls := 1
			if tc.first == uncertain {
				wantCalls++
			}
			if tc.review != "" {
				wantCalls++
			}
			assert.Equal(t, wantCalls, calls)
		})
	}
}

func TestAnswerPlan(t *testing.T) {
	ctx := t.Context()
	b := testBank(t, recordConfig())
	require.NoError(t, b.Record(ctx, "s", []Message{{ID: "1", Speaker: "Lee", Text: "Hello", At: time.Now()}}))
	for _, tc := range []struct {
		name, plan string
		wantErr    bool
		vectors    int
	}{
		{"direct", `{"queries":[]}`, false, 1},
		{"single", `{"queries":["a"]}`, false, 1},
		{"aligned", `{"queries":["a","b"]}`, false, 3},
		{"off topic", `{"queries":["a","unrelated"]}`, false, 3},
		{"invalid", `{}`, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inputs, calls := 0, 0
			b.cfg.Embedder = EmbedBatchFunc(func(_ context.Context, texts []string) ([][]float32, error) {
				inputs += len(texts)
				out := make([][]float32, len(texts))
				for i, text := range texts {
					out[i] = []float32{1, 0}
					if text == queryPrefix+"unrelated" {
						out[i] = []float32{0, 1}
					}
				}
				return out, nil
			})
			b.cfg.Generator = GenerateFunc(func(_ context.Context, prompt string) (string, error) {
				calls++
				if calls == 1 {
					return `{"answer":"draft","abstain":false}`, nil
				}
				assert.Equal(t, reader.Plan+"hello", prompt)
				return tc.plan, nil
			})
			got, err := b.Answer(ctx, "hello", 0)
			if tc.wantErr {
				assert.Error(t, err)
				assert.Empty(t, got)
			} else {
				require.NoError(t, err)
				assert.Equal(t, "draft", got)
			}
			assert.Equal(t, tc.vectors, inputs)
			assert.Equal(t, 2, calls)
		})
	}
}

func TestInterleave(t *testing.T) {
	list := func(ids string) []candidate {
		var hits []candidate
		for _, id := range ids {
			hits = append(hits, candidate{message: Message{ID: string(id)}})
		}
		return hits
	}
	assert.Equal(t, list("abcgfde"), interleave([][]candidate{list("abcdefg"), list("bag"), list("gf")}))
}
