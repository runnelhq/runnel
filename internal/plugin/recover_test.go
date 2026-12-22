package plugin

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/plugintrust"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// A plugin that crashed is started again for the next use in the run, e.g. a retry of
// the action (ADR 0019).
func TestSessionStartsAgainAfterCrash(t *testing.T) {
	p, o, _ := testPlugin(t, "normal")
	ctx := context.Background()
	first, err := Start(ctx, p, o)
	if err != nil {
		t.Fatal(err)
	}
	s := NewSession(o.ProjectDir, "", plugintrust.Store{User: filepath.Join(t.TempDir(), "trust.json")}, nil)
	defer s.Close()
	s.procs[p.Name] = first
	log := func(slog.Level, string) {}
	if pr, err := s.process(ctx, p.Name, log); err != nil || pr != first {
		t.Fatalf("a running plugin is kept: %v", err)
	}
	if _, err := first.Execute(ctx, "demo.echo", map[string]any{"text": "crash"}, ExecContext{}); err == nil {
		t.Fatal("no crash")
	}
	<-first.conn.Done()
	// The plugin is not part of the project here: that it is looked for shows the new start.
	if _, err := s.process(ctx, p.Name, log); err == nil || !strings.Contains(err.Error(), "cannot be loaded") {
		t.Errorf("not started again: %v", err)
	}
}

// A value JSON does not have goes to the error link, or ends the transform with a
// message that names the field; the plugin goes on.
func TestStreamInfinite(t *testing.T) {
	p, o, _ := testPlugin(t, "normal")
	ctx := context.Background()
	pr, err := Start(ctx, p, o)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pr.Close() }()
	rec := func(name string, v any) record.Record {
		return record.New(record.Field{Name: "name", Value: name}, record.Field{Name: "v", Value: v})
	}
	in := func() <-chan transform.Batch {
		ch := make(chan transform.Batch, 2)
		ch <- transform.Batch{rec("a", 1.5), rec("b", math.Inf(1)), rec("c", map[string]any{"x": []any{math.NaN()}})}
		ch <- transform.Batch{rec("d", 2.5)}
		close(ch)
		return ch
	}
	config := map[string]any{"field": "name"}
	var got, failed []string
	out := transform.NewOutput("up", func(r record.Record) error {
		v, _ := r.Get("name")
		got = append(got, v.(string))
		return nil
	}, func(slog.Level, string) {})
	err = pr.Stream(ctx, "demo.upper", config, StreamContext{}, in(), out, nil)
	if err == nil || !strings.Contains(err.Error(), `record 2, field "v": a plugin cannot get the value NaN or infinite`) {
		t.Errorf("without error link: %v", err)
	}
	got = nil
	out.WithErrorLinks(func(r record.Record) error {
		v, _ := r.Get("name")
		failed = append(failed, v.(string))
		return nil
	})
	if err := pr.Stream(ctx, "demo.upper", config, StreamContext{}, in(), out, nil); err != nil {
		t.Fatalf("with error link: %v", err)
	}
	if strings.Join(got, "") != "AD" || strings.Join(failed, "") != "bc" {
		t.Errorf("passed %v, failed %v", got, failed)
	}
}

// BenchmarkSend compares the check of the values (check) with encoding the same batch for
// the plugin (encode), per batch of 500 records.
func BenchmarkSend(b *testing.B) {
	batch := make(transform.Batch, 500)
	for i := range batch {
		batch[i] = record.New(record.Field{Name: "id", Value: int64(i)}, record.Field{Name: "name", Value: "Müller"},
			record.Field{Name: "amount", Value: 12.5}, record.Field{Name: "tags", Value: []any{"a", 1.5}})
	}
	b.Run("check", func(b *testing.B) {
		b.ReportAllocs()
		var read int64
		for b.Loop() {
			if _, ok := sendable(context.Background(), batch, &read, nil); !ok {
				b.Fatal("not sendable")
			}
		}
	})
	b.Run("encode", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			rows := make([][]any, len(batch))
			for i, rec := range batch {
				rows[i] = encodeRow(rec)
			}
			if _, err := json.Marshal(batchMsg{Rows: rows}); err != nil {
				b.Fatal(err)
			}
		}
	})
}
