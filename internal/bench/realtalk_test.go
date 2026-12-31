package bench

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRealTalk(t *testing.T) {
	data := map[string]json.RawMessage{
		"session_1": []byte(`[{"dia_id":"D1:1","speaker":"A","date_time":"31.12.2023, 23:59:59","clean_text":"hola","blip_caption":"lake"}]`),
		"session_2": []byte(`[{"dia_id":"D2:1","speaker":"B","date_time":"01.01.2024, 00:01:01","clean_text":"sí"}]`),
		"qa":        []byte(`[{"question":"q","answer":"a","category":1},{"question":"where","answer":"secret","category":2,"evidence":["D1:1"]}]`),
	}
	h, err := realChat("chat", data, func(id string) bool { return id == "chat/1" })
	require.NoError(t, err)
	require.Len(t, h.Messages, 2)
	require.Len(t, h.Messages[0], 1)
	assert.Equal(t, "hola\n[Image: lake]", h.Messages[0][0].Text)
	assert.Equal(t, "2023-12-31T23:59:59Z", h.Messages[0][0].At.Format(time.RFC3339))
	require.Len(t, h.Cases, 1)
	c := h.Cases[0]
	assert.Equal(t, "chat/1", c.ID)
	assert.Equal(t, 2, c.Category)
	assert.NotContains(t, c.readerPrompt("packet"), "secret")
	assert.False(t, h.datedConversation())
	m := testModels(t, 0)
	for prompt, reply := range map[string]string{
		c.readerPrompt("packet"):                          `{"answer":"here"}`,
		fmt.Sprintf(realJudge, "where", "secret", "here"): `{"score":0.75}`,
	} {
		_, err := m.db.Exec("INSERT INTO responses VALUES(?,?)", responseKey(prompt), []byte(reply))
		require.NoError(t, err)
	}
	row, err := m.evaluate(t.Context(), "realtalk", c, "packet", "")
	require.NoError(t, err)
	assert.Equal(t, 0.75, row.Score)
	data["session_1"] = []byte(`[{"date_time":"bad"}]`)
	_, err = realChat("chat", data, func(string) bool { return true })
	assert.Error(t, err)
}
