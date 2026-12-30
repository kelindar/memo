package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStructuredRetry(t *testing.T) {
	t.Chdir(t.TempDir())
	x := retryInput{ID: "a", Kind: "multi-session", Date: "2023/05/30 (Tue) 23:40", Packet: "첫 기록", Alternate: "두 번째 기록", Q: question{Question: "언제?", Answer: "월요일"}}
	h := longHistory{ID: x.ID, Kind: x.Kind, Question: x.Q.Question, Answer: x.Q.Answer}
	suffix, err := x.suffix()
	require.NoError(t, err)
	require.Equal(t, "\nQuestion from user on 2023-05-30: 언제?", suffix)
	first := structuredPrompt() + x.Packet + suffix
	r := new(router)
	t.Run("flag only", func(t *testing.T) {
		cached(t, first, `{"answer":"Not enough information","abstain":false}`)
		cached(t, h.judgePrompt("Not enough information"), `{"correct":false}`)
		y, err := r.retryOnce(t.Context(), x, "structured-retry")
		require.NoError(t, err)
		require.Empty(t, y.Second)
		require.False(t, y.Abstain)
	})
	t.Run("other language", func(t *testing.T) {
		cached(t, first, `{"answer":"모르겠습니다","abstain":true}`)
		cached(t, h.judgePrompt("모르겠습니다"), `{"correct":false}`)
		cached(t, trialPrompt+x.Alternate+suffix, `{"answer":"월요일"}`)
		cached(t, h.judgePrompt("월요일"), `{"correct":true}`)
		y, err := r.retryOnce(t.Context(), x, "structured-retry")
		require.NoError(t, err)
		require.True(t, y.Abstain)
		require.False(t, y.FirstCorrect)
		require.True(t, y.FinalCorrect)
		require.Equal(t, "월요일", y.Second)
	})
	t.Run("missing flag", func(t *testing.T) {
		cached(t, first, `{"answer":"?"}`)
		_, err := r.retryOnce(t.Context(), x, "structured-retry")
		require.ErrorContains(t, err, "invalid structured answer")
	})
	x.Complement = "추가 기록"
	prefix, _, _ := strings.Cut(trialPrompt, "Return JSON only")
	classifier := prefix + completenessRule + x.Packet + suffix
	for _, state := range []string{"complete", "unsupported", "partial"} {
		t.Run(state, func(t *testing.T) {
			cached(t, classifier, `{"answer":"일요일","evidence":"`+state+`"}`)
			cached(t, h.judgePrompt("일요일"), `{"correct":false}`)
			second := strings.Replace(trialPrompt, "Return JSON only", aggregationRule+"Return JSON only", 1)
			cached(t, second+x.Complement+suffix, `{"answer":"월요일"}`)
			cached(t, h.judgePrompt("월요일"), `{"correct":true}`)
			y, err := r.retryOnce(t.Context(), x, "retry-combined")
			require.NoError(t, err)
			require.Equal(t, state, y.Evidence)
			require.Equal(t, state == "partial", y.Second != "")
			require.Equal(t, state == "partial", y.FinalCorrect)
		})
	}
	t.Run("unknown state", func(t *testing.T) {
		cached(t, classifier, `{"answer":"?","evidence":"unknown"}`)
		_, err := r.retryOnce(t.Context(), x, "retry-completeness")
		require.ErrorContains(t, err, "invalid evidence class")
	})
}
