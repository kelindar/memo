package bench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kelindar/memo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBeamMessages(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "chat.json"), []byte("[{}]"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "chat_trunecated.json"), []byte(`[{"plan-1":[
 {"turns":[[{"role":"user","content":"first ->-> 1","index":"1"},{"content":" ","time_anchor":"May-03-2024"}]]},
 {"turns":[[{"role":"assistant","content":"second ->-> 1","index":"2"}]]}
 ]}]`), 0600))
	sessions, err := beamMessages(dir, "10M")
	require.NoError(t, err)
	assert.Equal(t, [][]memo.Message{
		{{ID: "0", At: time.Unix(0, 0).UTC(), Speaker: "user", Text: "first"}},
		{{ID: "1", At: time.Date(2024, 5, 3, 0, 0, 0, 1, time.UTC), Speaker: "assistant", Text: "second ->-> 1"}},
	}, sessions)
}

func TestHistories(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.Mkdir(".locomo", 0700))
	require.NoError(t, os.WriteFile(".locomo/lme.json", []byte(`[{"question_id":"skip"},{"question_id":"a","question":"when","answer":42,"question_date":"2024/05/04 (Sat) 11:30","question_type":"temporal","haystack_dates":["2024/05/03 (Fri) 16:00"],"haystack_sessions":[[{"content":" "},{"content":" x ","role":"user"}]]}]`), 0600))
	require.NoError(t, os.WriteFile("locomo10.json", []byte(`[{"sample_id":"b","conversation":{"session_1_date_time":"4:00 pm on 3 May, 2024","session_1":[{"dia_id":"id","speaker":"me","text":"x"}]},"qa":[{},{"question":"how","category":5}]}]`), 0600))
	for _, tc := range []struct {
		ds string
		q  Case
		m  memo.Message
	}{
		{"longmemeval", Case{ID: "a", Question: "when", Reference: float64(42), Date: "2024-05-04", Kind: "temporal"}, memo.Message{ID: "0-1", Speaker: "user", At: time.Date(2024, 5, 3, 16, 0, 0, 1, time.UTC), Text: " x "}},
		{"locomo", Case{ID: "b/1", Question: "how", Category: 5}, memo.Message{ID: "id", Speaker: "me", At: time.Date(2024, 5, 3, 16, 0, 0, 0, time.UTC), Text: "x"}},
	} {
		t.Run(tc.ds, func(t *testing.T) {
			var got []History
			require.NoError(t, histories(tc.ds, map[string]float64{tc.q.ID: 0}, func(h History) error { got = append(got, h); return nil }))
			assert.Equal(t, []History{{Cases: []Case{tc.q}, Messages: [][]memo.Message{{tc.m}}}}, got)
		})
	}
}
