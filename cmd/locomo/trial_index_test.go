package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/kelindar/memo"
	"github.com/kelindar/s3"
	"github.com/kelindar/s3/aws"
	"github.com/kelindar/s3/mock"
	"github.com/kelindar/table"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProfileSources(t *testing.T) {
	docs := []trialDoc{
		{sources: []memo.Message{{ID: "a", Speaker: "Jo"}}},
		{sources: []memo.Message{{ID: "b", Speaker: "Bo"}}},
		{sources: []memo.Message{{ID: "c", Speaker: "Jo"}}},
	}
	topics, err := parseTopics(`{"topics":[
        {"person":"Jo","summary":"visited Rome twice","ids":[1,0,1,2,3,8]},
        {"person":"Jo","summary":"duplicate","ids":[1]},
        {"person":"Bo","summary":"stayed home","ids":[2]}]}`, docs)
	require.NoError(t, err)
	require.Len(t, topics, 2)
	assert.Equal(t, "Jo: visited Rome twice", topics[0].text)
	assert.Equal(t, []memo.Message{docs[0].sources[0], docs[2].sources[0]}, topics[0].sources)
	assert.Equal(t, docs[1].sources, topics[1].sources)
	_, err = parseTopics(`{"topics":[{"person":"Jo","summary":"wrong person","ids":[2]}]}`, docs)
	assert.Error(t, err)
}

func TestTrialIndex(t *testing.T) {
	ctx := t.Context()
	server := mock.New("trial", "us-east-1")
	t.Cleanup(server.Close)
	key := aws.DeriveKey(server.URL(), "access", "secret", "us-east-1", "s3")
	store, err := table.New("s3://trial/test", table.WithBucket(s3.NewBucket(key, "trial")), table.WithFlushInterval(time.Millisecond))
	require.NoError(t, err)
	defer store.Close(context.Background())
	s := sample{Conversation: map[string]json.RawMessage{
		"session_1":           json.RawMessage(`[{"dia_id":"a","blip_caption":"purple hair","query":"never embed"}]`),
		"session_1_date_time": json.RawMessage(`"2023"`),
	}}
	for _, variant := range []string{"captions", "factvectors", "relations", "atomic"} {
		t.Run(variant, func(t *testing.T) {
			rows, err := store.Open(ctx, variant, table.Schema{"sources": "JSON", "narrative": "TEXT", "embedding": "VECTOR8(2)"})
			require.NoError(t, err)
			_, receipt := rows.Write(ctx, "m:a", func(row *table.Row) error {
				if err := row.Set("sources", []memo.Message{{ID: "a", At: time.Unix(100, 0), Speaker: "Jo", Text: "new look"}}); err != nil {
					return err
				}
				if err := row.Set("narrative", "dyed hair"); err != nil {
					return err
				}
				return row.Set("embedding", []float32{1, 0})
			})
			require.NoError(t, receipt.Wait())
			if variant == "relations" {
				t.Chdir(t.TempDir())
				cached(t, relationPrompt+"Speaker: Jo\n1 1970-01-01 dyed hair\n", `{"changed appearance":{"1":"dyed hair"}}`)
			}
			if variant == "atomic" {
				t.Chdir(t.TempDir())
				cached(t, atomPrompt+"1. Jo: new look\n", `{"1":["Jo dyed hair","Jo changed appearance"],"9":["invalid","ignored"]}`)
			}
			var texts []string
			err = new(router).indexTrial(ctx, s, rows, func(_ context.Context, input []string) ([][]float32, error) {
				texts = input
				vectors := make([][]float32, len(input))
				for i := range vectors {
					vectors[i] = []float32{0, 1}
				}
				return vectors, nil
			}, variant)
			require.NoError(t, err)
			evidence, err := trialEvidence(ctx, rows, []float32{0, 1}, "Jo", false, false, nil)
			require.NoError(t, err)
			if variant == "relations" {
				assert.Equal(t, []string{"Jo changed appearance: dyed hair"}, texts)
				assert.Equal(t, "[1970-01-01]\nJo: new look\n", evidence)
				for _, query := range []string{"What has Jo changed?", "What has Bo changed?", "When did Jo change?"} {
					got, err := trialEvidence(ctx, rows, []float32{0, 1}, query, false, false, nil)
					require.NoError(t, err)
					want := evidence
					if query == "What has Jo changed?" {
						want = "Jo changed appearance: dyed hair\n" + want
					}
					assert.Equal(t, want, got)
				}
			} else if variant == "atomic" {
				assert.Equal(t, []string{"Jo dyed hair", "Jo changed appearance"}, texts)
				assert.Equal(t, "[1970-01-01]\nJo: new look\n", evidence)
				hits := []candidate{{message: memo.Message{ID: "a", At: time.Unix(100, 0), Speaker: "Jo", Text: "new look"}}}
				cached(t, searchPrompt+evidence+"Question: What changed?", `{"query":"What did Jo dye?"}`)
				err = new(router).searchAgain(ctx, rows, func(_ context.Context, input []string) ([][]float32, error) {
					assert.Equal(t, []string{instruction + "What did Jo dye?"}, input)
					return [][]float32{{0, 1}}, nil
				}, "What changed?", hits)
				require.NoError(t, err)
				assert.InDelta(t, .55/61, hits[0].score, 1e-9)
			} else if variant == "captions" {
				assert.Equal(t, []string{"Jo: new look [Image caption: purple hair]\n"}, texts)
				assert.Contains(t, evidence, "[Image caption: purple hair]")
			} else {
				assert.Equal(t, []string{"Jo: dyed hair"}, texts)
				assert.Equal(t, "[1970-01-01]\nJo: new look\n", evidence)
			}
		})
	}
}
