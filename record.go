package memo

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kelindar/table"
)

func valid(s string) bool { return strings.TrimSpace(s) != "" && utf8.ValidString(s) }

func readMessage(row table.Row) (Message, string, error) {
	id, err := url.PathUnescape(strings.TrimPrefix(row.ID(), "m:"))
	at, _ := row.Get[time.Time]("at")
	speaker, _ := row.Get[string]("speaker")
	text, _ := row.Get[string]("text")
	stream, _ := row.Get[string]("stream")
	if err != nil || row.ID() != "m:"+url.PathEscape(id) || !valid(id) || at.IsZero() || !valid(stream) || !valid(speaker) || !valid(text) {
		return Message{}, "", fmt.Errorf("memo: invalid row %q", row.ID())
	}
	return Message{ID: id, At: at.UTC(), Speaker: speaker, Text: text}, stream, nil
}

// Record embeds sentences in each new message. Retry the page after a partial write.
func (b *Bank) Record(ctx context.Context, stream string, messages []Message) error {
	if len(messages) == 0 {
		return nil
	}
	if !valid(stream) {
		return errors.New("memo: invalid stream")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.recover(ctx); err != nil {
		return err
	}
	seen := make(map[string]Message, len(messages))
	var pending []Message
	var inputs []string
	var counts []int
	for _, m := range messages {
		if !valid(m.ID) || !valid(m.Text) || !valid(m.Speaker) {
			return errors.New("memo: missing or invalid message field")
		}
		if m.At.IsZero() || !time.Unix(0, m.At.UnixNano()).Equal(m.At) {
			return errors.New("memo: invalid timestamp")
		}
		m.At = m.At.UTC()
		if prior, ok := seen[m.ID]; ok {
			if prior != m {
				return fmt.Errorf("memo: conflicting message %q", m.ID)
			}
			continue
		}
		seen[m.ID] = m

		row, err := b.rows.Read(ctx, "m:"+url.PathEscape(m.ID))
		switch {
		case errors.Is(err, table.ErrNotFound):
			pending = append(pending, m)
			parts := sentences(m.Text)
			counts = append(counts, len(parts))
			for _, part := range parts {
				inputs = append(inputs, m.Speaker+": "+part+"\n")
			}
		case err != nil:
			return fmt.Errorf("read message %q: %w", m.ID, err)
		default:
			stored, owner, err := readMessage(row)
			if err != nil {
				return err
			}
			if stored != m || owner != stream {
				return fmt.Errorf("memo: conflicting message %q", m.ID)
			}
		}
	}
	if len(pending) == 0 {
		return nil
	}
	vectors, err := b.embed(ctx, inputs)
	if err != nil {
		return err
	}
	memories := make([]memory, len(pending))
	for i, n := range counts {
		memories[i], err = buildMemory(vectors[:n])
		if err != nil {
			return fmt.Errorf("index message %q: %w", pending[i].ID, err)
		}
		vectors = vectors[n:]
	}
	receipts := make([]table.Receipt, len(pending))
	for i, m := range pending {
		_, receipts[i] = b.rows.Write(ctx, "m:"+url.PathEscape(m.ID), func(row *table.Row) error {
			for name, v := range map[string]any{"stream": stream, "at": m.At, "speaker": m.Speaker, "text": m.Text, "embedding": memories[i].vector, "chunks": memories[i].chunks} {
				if err := row.Set(name, v); err != nil {
					return fmt.Errorf("set %s: %w", name, err)
				}
			}
			return nil
		})
	}
	for i, r := range receipts {
		if err := r.Wait(); err != nil {
			b.needsFlush = true
			return fmt.Errorf("save message %q: %w", pending[i].ID, err)
		}
	}
	return nil
}
