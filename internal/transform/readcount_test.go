package transform

import (
	"errors"
	"log/slog"
	"testing"

	"github.com/runnelhq/runnel/internal/record"
)

func TestReadCount(t *testing.T) {
	var logged []string
	var failed []record.Record
	out := NewOutput("in", func(record.Record) error { return nil }, func(_ slog.Level, msg string) {
		logged = append(logged, msg)
	}).WithErrorLinks(func(r record.Record) error {
		failed = append(failed, r)
		return nil
	})
	var c ReadCount
	c.Log(out, "row", "a.csv")
	if n := c.Next(); n != 1 {
		t.Errorf("Next = %d, want 1", n)
	}
	c.Log(out, "row", "a.csv")
	c.Next()
	if err := c.Fail(out, record.FromFields([]record.Field{{Name: "a", Value: "x"}}), "a", errors.New("bad")); err != nil {
		t.Fatal(err)
	}
	c.Log(out, "record", "b.json")
	want := []string{"read 0 rows from a.csv", "read 1 row from a.csv", "read 2 records from b.json, 1 with errors"}
	if len(logged) != len(want) {
		t.Fatalf("logged %q, want %q", logged, want)
	}
	for i := range want {
		if logged[i] != want[i] {
			t.Errorf("log %d = %q, want %q", i, logged[i], want[i])
		}
	}
	if len(failed) != 1 || c.Read != 2 || c.Failed != 1 {
		t.Errorf("failed %d, counts %+v", len(failed), c)
	}
}

func TestReadCountFailWithoutErrorLinks(t *testing.T) {
	out := NewOutput("in", func(record.Record) error { return nil }, nil)
	var c ReadCount
	if err := c.Fail(out, record.Record{}, "", errors.New("bad")); err == nil {
		t.Error("Fail without error links: no error")
	}
}
