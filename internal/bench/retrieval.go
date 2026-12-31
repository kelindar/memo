package bench

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/kelindar/memo"
	"github.com/tiktoken-go/tokenizer"
)

func (m *models) vectors(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for start := 0; start < len(texts); start += 128 {
		var missing []string
		var indices []int
		for i := start; i < min(start+128, len(texts)); i++ {
			key := sha256.Sum256([]byte(qwen + "/512/" + texts[i]))
			var blob []byte
			err := m.db.QueryRowContext(ctx, "SELECT value FROM vectors WHERE key=?", key[:]).Scan(&blob)
			if err == sql.ErrNoRows {
				missing = append(missing, texts[i])
				indices = append(indices, i)
				continue
			}
			if err != nil {
				return nil, err
			}
			out[i] = make([]float32, 512)
			if n, err := binary.Decode(blob, binary.LittleEndian, out[i]); err != nil || n != len(blob) {
				return nil, fmt.Errorf("invalid cached vector %x", key)
			}
		}
		if len(missing) == 0 {
			continue
		}
		vs, err := m.embed(ctx, missing)
		if err != nil {
			return nil, err
		}
		for j, i := range indices {
			out[i] = vs[j]
			key := sha256.Sum256([]byte(qwen + "/512/" + texts[i]))
			blob, err := binary.Append(nil, binary.LittleEndian, vs[j])
			if err != nil {
				return nil, err
			}
			if _, err = m.db.ExecContext(ctx, "INSERT OR IGNORE INTO vectors(key,value) VALUES(?,?)", key[:], blob); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// Invalidate packets on retrieval changes, keeping embeddings and model responses reusable.
func revision() ([]byte, error) {
	h := sha256.New()
	for _, glob := range []string{"go.mod", "*.go", "internal/segment/*.go", "internal/bench/retrieval.go"} {
		paths, err := filepath.Glob(glob)
		if err != nil {
			return nil, err
		}
		for _, path := range paths {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			fmt.Fprintf(h, "%s:%x\n", path, sha256.Sum256(b))
		}
	}
	return h.Sum(nil), nil
}

type retrieval struct {
	ranks   *sql.DB
	version []byte
	embed   memo.EmbedBatchFunc
	limit   int
}

func (r retrieval) packets(ctx context.Context, h History) ([]string, error) {
	hash := sha256.New()
	hash.Write(r.version)
	if r.limit != DefaultEvidence {
		fmt.Fprintf(hash, "bytes=%d\n", r.limit)
	}
	if err := json.NewEncoder(hash).Encode(h.Messages); err != nil {
		return nil, err
	}
	prefix := hash.Sum(nil)
	var bank *memo.Bank
	packets := make([]string, len(h.Cases))
	for i, c := range h.Cases {
		key := sha256.Sum256(append(prefix, c.Prefix+"\x00"+c.Question...))
		var blob []byte
		err := r.ranks.QueryRowContext(ctx, "SELECT value FROM rankings WHERE key=?", key[:]).Scan(&blob)
		if err == nil {
			var row struct{ Packet string }
			if err = json.Unmarshal(blob, &row); err != nil {
				return nil, err
			}
			packets[i] = row.Packet
			continue
		}
		if err != sql.ErrNoRows {
			return nil, err
		}
		if bank == nil {
			var closeBank func()
			bank, closeBank, err = newBank(ctx, r.embed)
			if err != nil {
				return nil, err
			}
			defer closeBank()
			for j, ms := range h.Messages {
				if err = bank.Record(ctx, strconv.Itoa(j), ms); err != nil {
					return nil, err
				}
			}
		}
		limit := r.limit
		var count func(string) int
		var countErr error
		if c.Prefix != "" {
			enc, err := tokenizer.Get(tokenizer.O200kBase)
			if err != nil {
				return nil, err
			}
			count = func(s string) int {
				n, e := enc.Count(s)
				if e != nil {
					countErr = e
				}
				return n
			}
			limit = 7988 - count(c.Prefix)
		}
		packet, err := bank.Evidence(ctx, c.Question, limit, count)
		if err != nil {
			return nil, err
		}
		packet = c.Prefix + packet
		if packet == c.Prefix || (count == nil && len(packet) > r.limit) || (count != nil && count(packet) > 8000) {
			return nil, fmt.Errorf("%s: invalid evidence size", c.ID)
		}
		if countErr != nil {
			return nil, countErr
		}
		packets[i] = packet
		blob, err = json.Marshal(struct {
			Packet string
			Bytes  int
		}{packet, len(packet)})
		if err != nil {
			return nil, err
		}
		if _, err = r.ranks.ExecContext(ctx, "INSERT OR IGNORE INTO rankings(key,value) VALUES(?,?)", key[:], blob); err != nil {
			return nil, err
		}
	}
	return packets, nil
}
