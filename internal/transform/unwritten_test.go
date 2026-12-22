package transform

import (
	"log/slog"
	"slices"
	"testing"

	"github.com/runnelhq/runnel/internal/record"
)

func TestUnwritten(t *testing.T) {
	var logs []string
	out := NewOutput("out", nil, func(level slog.Level, msg string) {
		if level != slog.LevelWarn {
			t.Errorf("level %v", level)
		}
		logs = append(logs, msg)
	})
	u := Unwritten{}
	cols := []string{"a"}
	u.Warn(out, record.New(record.Field{Name: "a", Value: 1}), cols)
	u.Warn(out, record.New(record.Field{Name: "a", Value: 1}, record.Field{Name: "b", Value: 2}), cols)
	u.Warn(out, record.New(record.Field{Name: "c", Value: 1}, record.Field{Name: "b", Value: 2}), cols)
	u.Warn(out, record.New(record.Field{Name: "d", Value: 1}), cols) // as many fields as columns, but another one
	want := []string{
		`the field "b" is not written: the first record has no such field; list the columns with fields:`,
		`the field "c" is not written: the first record has no such field; list the columns with fields:`,
		`the field "d" is not written: the first record has no such field; list the columns with fields:`,
	}
	if !slices.Equal(logs, want) {
		t.Errorf("logs %q", logs)
	}
}
