package core

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
	"github.com/runnelhq/runnel/internal/transforms/transformtest"
)

func logMessages(logs []transformtest.Logged) string {
	var out []string
	for _, l := range logs {
		out = append(out, l.Msg)
	}
	return strings.Join(out, "\n")
}

// TestLogMessage: with message, every n-th record writes the evaluated text instead of
// the record (with the values of the run); all records pass on unchanged.
func TestLogMessage(t *testing.T) {
	tr := transformtest.New(t, logDefinition, map[string]any{"every": "2", "level": "debug",
		"message": "{{ params.PREFIX }} {{ record.name }}: {{ record.price * record.qty }}\nsecond line\n"})
	values := map[string]any{"params": map[string]any{"PREFIX": "Item"}, "vars": map[string]any{}, "env": map[string]any{}, "run": map[string]any{}}
	in := []record.Record{item("pen", "1.10", 3), item("ink", "0.99", 2), item("cap", "2.00", 1), item("box", "5.00", 4)}
	out, logs, err := transformtest.RunWithValues(context.Background(), tr, values, in...)
	if err != nil || len(out) != 4 {
		t.Fatalf("%d records, %v", len(out), err)
	}
	if v, _ := out[1].Get("name"); v != "ink" || out[1].Len() != 3 {
		t.Errorf("record changed: %v", out[1].Fields())
	}
	if got, want := logMessages(logs), "Item ink: 1.98\nsecond line\nItem box: 20\nsecond line"; got != want {
		t.Errorf("logs\n%s\nwant\n%s", got, want)
	}
	if logs[0].Level != slog.LevelDebug {
		t.Errorf("level %v", logs[0].Level)
	}
}

// A message without {{ … }} is written as it is; a single expression writes its value as
// text.
func TestLogMessageFixedAndValue(t *testing.T) {
	tr := transformtest.New(t, logDefinition, map[string]any{"message": "a record (price * qty)"})
	if _, logs, err := transformtest.Run(context.Background(), tr, item("pen", "1.10", 3)); err != nil || logMessages(logs) != "a record (price * qty)" {
		t.Errorf("fixed: %v %v", logs, err)
	}
	tr = transformtest.New(t, logDefinition, map[string]any{"message": "{{ record.qty }}"})
	if _, logs, err := transformtest.Run(context.Background(), tr, item("pen", "1.10", 3)); err != nil || logMessages(logs) != "3" {
		t.Errorf("value: %v %v", logs, err)
	}
}

// Without an error link, a message that cannot be evaluated stops the pipeline; with one,
// the record goes there unchanged instead of the data links.
func TestLogMessageError(t *testing.T) {
	tr := transformtest.New(t, logDefinition, map[string]any{"message": "{{ record.name > 1 }}"})
	if _, _, err := transformtest.Run(context.Background(), tr, item("pen", "1.10", 3)); err == nil || !strings.Contains(err.Error(), "record 1: message: expression {{ record.name > 1 }}") {
		t.Errorf("without error link: %v", err)
	}
	out, failed, logs, err := transformtest.RunWithErrorLink(context.Background(), tr, item("pen", "1.10", 3))
	if err != nil || len(out) != 0 || len(failed) != 1 || len(logs) != 0 {
		t.Fatalf("out %v, failed %v, logs %v, %v", out, failed, logs, err)
	}
	if v, _ := failed[0].Get("name"); v != "pen" {
		t.Errorf("failed record %v", failed[0].Fields())
	}
	// Only written records are evaluated: every 2 with one record writes nothing.
	tr = transformtest.New(t, logDefinition, map[string]any{"message": "{{ record.name > 1 }}", "every": 2})
	if out, _, err := transformtest.Run(context.Background(), tr, item("pen", "1.10", 3)); err != nil || len(out) != 1 {
		t.Errorf("every 2: %v %v", out, err)
	}
}

// Init checks the fields of the message and warns about fields, which have no effect
// with message; a syntax error is reported by New.
func TestLogMessageCheck(t *testing.T) {
	tr := transformtest.New(t, logDefinition, map[string]any{"message": "{{ record.nme }}", "fields": []any{"nope"}})
	ic := transform.NewInitContext(record.Schema{}.With("name", record.String))
	if _, err := tr.(transform.Initializer).Init(ic); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range ic.Problems() {
		got = append(got, fmt.Sprintf("%s %v %s", p.Path, p.Warning, p.Message))
	}
	if len(got) != 2 || got[0] != "fields true fields has no effect when message is set; the message is written instead of the record" ||
		!strings.HasPrefix(got[1], `message false field "nme" does not exist`) {
		t.Errorf("problems:\n%s", strings.Join(got, "\n"))
	}
	if _, err := logDefinition.New(map[string]any{"message": "{{ record.a + }}"}); err == nil || !strings.HasPrefix(err.Error(), "message: ") {
		t.Errorf("syntax error: %v", err)
	}
	// ${…} is resolved only when the pipeline runs; validate accepts it.
	if _, err := logDefinition.New(map[string]any{"message": "{{ record.a }} ${NAME}"}); err != nil {
		t.Errorf("variable: %v", err)
	}
}

// BenchmarkLog compares the record path (fields) with the message path, every record
// written.
func BenchmarkLog(b *testing.B) {
	for _, bc := range []struct {
		name string
		with map[string]any
	}{
		{"fields", map[string]any{"fields": []any{"name", "price"}}},
		{"message", map[string]any{"message": "{{ record.name }}: {{ record.price * record.qty }}"}},
	} {
		b.Run(bc.name, func(b *testing.B) {
			tr, err := newLog(bc.with)
			if err != nil {
				b.Fatal(err)
			}
			in := make([]record.Record, 1000)
			b.ReportAllocs()
			for b.Loop() {
				for i := range in {
					in[i] = item("pen", "1.10", int64(i))
				}
				if _, _, err := transformtest.Run(context.Background(), tr, in...); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
