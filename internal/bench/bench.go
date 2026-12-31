package bench

import (
	"context"
	"encoding/json"
	"os"
	"time"

	"github.com/kelindar/memo"
	"github.com/kelindar/s3"
	"github.com/kelindar/s3/aws"
	"github.com/kelindar/s3/mock"
	"github.com/kelindar/table"
)

type History struct {
	Messages [][]memo.Message
	Cases    []Case
}

type Case struct {
	ID, Question, Date, Kind, Prefix, Instructions string
	Category                                       int
	Reference                                      any
	Rubric                                         []string
}

type Result struct {
	ID       string
	Question string
	Score    float64
	Kind     string `json:",omitempty"`
	Answer   string
	Category int
	Packet   string
}

func readJSON(path string, dst any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dst)
}

func newBank(ctx context.Context, embed memo.EmbedBatchFunc) (*memo.Bank, func(), error) {
	return openBank(ctx, embed, nil)
}

func openBank(ctx context.Context, embed memo.EmbedBatchFunc, gen memo.Generator) (*memo.Bank, func(), error) {
	server := mock.New("memo-test", "us-east-1")
	server.SetRequestLogging(false)
	key := aws.DeriveKey(server.URL(), "access", "secret", "us-east-1", "s3")
	store, err := table.New("s3://memo-test/test", table.WithBucket(s3.NewBucket(key, "memo-test")), table.WithFlushInterval(time.Millisecond))
	if err != nil {
		server.Close()
		return nil, nil, err
	}
	closeBank := func() { store.Close(context.Background()); server.Close() }
	b, err := memo.Open(ctx, store, "episodes", memo.Config{Dims: 512, Embedder: embed, Generator: gen})
	if err != nil {
		closeBank()
		return nil, nil, err
	}
	return b, closeBank, nil
}
