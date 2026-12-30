package state

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/record"
)

func noLog(slog.Level, string) {}

func run(dir, id string) *State {
	return New(Config{Dir: dir}, Run{Environment: "prod", ID: id, Path: "workflows/a.workflow.yaml"})
}

// store runs a run of its own that sets key and succeeds.
func store(t *testing.T, dir, id, key string, v any) {
	t.Helper()
	s := run(dir, id)
	if err := s.Set(t.Context(), key, v); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(t.Context(), noLog); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, s *State, key string) any {
	t.Helper()
	e, ok, err := s.Get(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		return nil
	}
	return e.Value
}

// Every kind of value comes back in the next run as it was set.
func TestValues(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 3, 29, 1, 59, 59, 123456789, time.FixedZone("", 3600))
	for i, x := range []struct{ in, want any }{
		{"a text ${X} {{ y }}\n", "a text ${X} {{ y }}\n"},
		{"", ""},
		{int64(9007199254740993), int64(9007199254740993)},
		{7, int64(7)},
		{decimal.RequireFromString("12345678901234567890.1200"), decimal.RequireFromString("12345678901234567890.1200")},
		{0.1, 0.1},
		{true, true},
		{record.DateOf(at), record.DateOf(at)},
		{at, at},
		{[]any{int64(1), decimal.RequireFromString("0.10000000000000000001"), "x", nil}, []any{int64(1), decimal.RequireFromString("0.10000000000000000001"), "x", nil}},
		{map[string]any{"n": int64(9007199254740993), "at": at}, map[string]any{"n": int64(9007199254740993), "at": "2026-03-29T01:59:59.123456789+01:00"}},
	} {
		key := fmt.Sprintf("k%d", i)
		store(t, dir, "r", key, x.in)
		got := get(t, run(dir, "r2"), key)
		same := reflect.DeepEqual(got, x.want)
		if w, ok := x.want.(time.Time); ok {
			same = w.Equal(got.(time.Time))
		}
		if w, ok := x.want.(decimal.Decimal); ok {
			same = w.Equal(got.(decimal.Decimal))
		}
		if !same {
			t.Errorf("%#v: got %#v", x.in, got)
		}
	}
}

func TestRejected(t *testing.T) {
	s := run(t.TempDir(), "r")
	s.Secrets().Add("hunter2")
	for _, x := range []struct {
		key  string
		v    any
		want string
	}{
		{"", 1, "invalid key"},
		{"a/b", 1, "invalid key"},
		{"ä", 1, "invalid key"},
		{strings.Repeat("k", MaxKeyLength+1), 1, "more than 200"},
		{"k", nil, "null"},
		{"k", []byte("x"), "binary"},
		{"k", strings.Repeat("x", MaxValueBytes+1), "more than 65536"},
		{"k.hunter2", 1, "the key contains a secret"},
		{"k", "token=hunter2", "contains a secret"},
		{"k", "token=***", "contains a secret"},
		{"k", map[string]any{"a": []any{"hunter2"}}, "contains a secret"},
		{"k", []map[string]any{{"hunter2": 1}}, "contains a secret"},
	} {
		err := s.Set(t.Context(), x.key, x.v)
		if err == nil || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%q = %.20v: %v, want %q", x.key, x.v, err, x.want)
		}
		if err != nil && strings.Contains(err.Error(), "hunter2") {
			t.Errorf("the message shows the secret: %v", err)
		}
	}
	if err := run(t.TempDir(), "r").Set(t.Context(), "k", "***"); err != nil {
		t.Errorf("a run without secrets: %v", err)
	}
	var none *State
	if _, _, err := none.Get(t.Context(), "k"); err == nil || !strings.Contains(err.Error(), "no project") {
		t.Errorf("without a project: %v", err)
	}
	if err := New(Config{}, Run{}).Set(t.Context(), "k", 1); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Errorf("without a folder: %v", err)
	}
}

// A value belongs to an environment, and counts only once the run has succeeded.
func TestStored(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "p")
	s := run(dir, "r1")
	if get(t, s, "k") != nil {
		t.Error("a value in an empty state")
	}
	if err := s.Set(t.Context(), "k", "new"); err != nil {
		t.Fatal(err)
	}
	if get(t, s, "k") != "new" {
		t.Error("the run does not see its own value")
	}
	if get(t, run(dir, "r2"), "k") != nil {
		t.Error("another run sees a value that is not stored")
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder exists before the first value: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel() // cancelled after the run had succeeded
	if err := s.Finish(ctx, noLog); err != nil {
		t.Fatal(err)
	}
	if get(t, run(dir, "r2"), "k") != "new" {
		t.Error("the value was not stored")
	}
	if get(t, New(Config{Dir: dir}, Run{Environment: "test"}), "k") != nil {
		t.Error("the value is seen in another environment")
	}
}

// The changes of a call count if it is done.
func TestCall(t *testing.T) {
	dir := t.TempDir()
	s := run(dir, "r")
	ok, failed := s.Call(), s.Call()
	inner := ok.Call()
	for st, v := range map[*State]string{inner: "inner", failed: "failed"} {
		if err := st.Set(t.Context(), v, v); err != nil {
			t.Fatal(err)
		}
	}
	inner.Done()
	if get(t, ok, "inner") != "inner" || get(t, s, "inner") != nil {
		t.Error("the value of a call must count for its caller only")
	}
	ok.Done()
	if err := s.Finish(t.Context(), noLog); err != nil {
		t.Fatal(err)
	}
	if next := run(dir, "r2"); get(t, next, "inner") != "inner" || get(t, next, "failed") != nil {
		t.Error("want the value of the call that is done, not that of the failed one")
	}
}

// A run that has read and set a key fails if another run changed it in between.
func TestConflict(t *testing.T) {
	for name, x := range map[string]struct {
		before, read, called bool
		want                 string
	}{
		"changed":            {before: true, read: true, want: `"k" was changed by run other after this run had read it`},
		"new":                {read: true, want: `"k" was changed by run other after this run had read it`},
		"read in a call":     {before: true, read: true, called: true, want: `"k" was changed by run other after this run had read it`},
		"not read: last one": {before: true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if x.before {
				store(t, dir, "first", "k", 1)
			}
			s := run(dir, "r")
			if x.read {
				from := s
				if x.called {
					from = s.Call()
				}
				get(t, from, "k")
				from.Done()
			}
			for _, key := range []string{"k", "l"} {
				if err := s.Set(t.Context(), key, 3); err != nil {
					t.Fatal(err)
				}
			}
			store(t, dir, "other", "k", 2)
			err := s.Finish(t.Context(), noLog)
			next := run(dir, "next")
			if x.want == "" {
				if err != nil || get(t, next, "k") != int64(3) {
					t.Errorf("%v, k = %v", err, get(t, next, "k"))
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), x.want) {
				t.Errorf("%v, want %q", err, x.want)
			}
			if get(t, next, "k") != int64(2) || get(t, next, "l") != nil {
				t.Error("nothing of the run may be stored")
			}
		})
	}
}

// The same value stored again counts as a change (the revision, not the value, counts), a
// deleted one too.
func TestConflictRevision(t *testing.T) {
	dir := t.TempDir()
	store(t, dir, "first", "k", 1)
	s := run(dir, "r")
	get(t, s, "k")
	if err := s.Set(t.Context(), "k", 2); err != nil {
		t.Fatal(err)
	}
	db, err := open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), "DELETE FROM state"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if err := s.Finish(t.Context(), noLog); err == nil || !strings.Contains(err.Error(), "was deleted") {
		t.Errorf("deleted: %v", err)
	}
	store(t, dir, "again", "k", 1)
	if err := s.Finish(t.Context(), noLog); err == nil || !strings.Contains(err.Error(), "changed by run again") {
		t.Errorf("set again: %v", err)
	}
}

// Two calls of a run have read different values: the run fails, whichever ended first.
func TestConflictBetweenCalls(t *testing.T) {
	for _, first := range []int{0, 1} {
		dir := t.TempDir()
		s := run(dir, "r")
		calls := []*State{s.Call(), s.Call()}
		get(t, calls[0], "k")
		store(t, dir, "other", "k", 1)
		get(t, calls[1], "k")
		calls[first].Done()
		calls[1-first].Done()
		if err := s.Set(t.Context(), "k", 2); err != nil {
			t.Fatal(err)
		}
		if err := s.Finish(t.Context(), noLog); err == nil || !strings.Contains(err.Error(), "changed by run other") {
			t.Errorf("call %d first: %v", first, err)
		}
	}
}

// Runs in several goroutines count up: each value is stored or its run fails, none is lost.
func TestConcurrently(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	var mu sync.Mutex
	stored := 0
	for i := range 8 {
		wg.Go(func() {
			for range 5 {
				s := run(dir, fmt.Sprintf("r%d", i))
				e, ok, err := s.Get(t.Context(), "n")
				if err != nil {
					t.Error(err)
					return
				}
				n := int64(0)
				if ok {
					n = e.Value.(int64)
				}
				if err := s.Set(t.Context(), "n", n+1); err != nil {
					t.Error(err)
					return
				}
				switch err := s.Finish(t.Context(), noLog); {
				case err == nil:
					mu.Lock()
					stored++
					mu.Unlock()
				case !strings.Contains(err.Error(), "was changed by run"):
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	if n := get(t, run(dir, "last"), "n"); n != int64(stored) || stored == 0 {
		t.Errorf("n = %v after %d stored runs", n, stored)
	}
}

func TestNotSaved(t *testing.T) {
	dir := t.TempDir()
	store(t, dir, "first", "k", 1)
	for name, cfg := range map[string]Config{"read only": {Dir: dir, NoSave: "run from the editor"}, "empty": {Empty: true}, "empty on request": {Dir: dir, Empty: true, NoSave: "run from the editor"}} {
		s := New(cfg, Run{Environment: "prod", ID: "r"})
		if got := get(t, s, "k"); (got == nil) != cfg.Empty {
			t.Errorf("%s: k = %v", name, got)
		}
		if err := s.Set(t.Context(), "k", 2); err != nil {
			t.Fatal(err)
		}
		if get(t, s, "k") != int64(2) {
			t.Errorf("%s: the run does not see its own value", name)
		}
		var log []string
		if err := s.Finish(t.Context(), func(_ slog.Level, m string) { log = append(log, m) }); err != nil {
			t.Error(err)
		}
		if want := map[bool]string{true: `state "k" not saved: run from the editor`}[cfg.NoSave != ""]; strings.Join(log, "\n") != want {
			t.Errorf("log %q, want %q", log, want)
		}
		if get(t, run(dir, "next"), "k") != int64(1) {
			t.Errorf("%s: the state was changed", name)
		}
	}
}

// Too many keys are refused when they are set, also those not stored yet.
func TestMaxKeys(t *testing.T) {
	dir := t.TempDir()
	s := run(dir, "r")
	for i := range MaxKeys - 1 {
		s.pending[fmt.Sprintf("k%d", i)] = Entry{Value: "x"}
	}
	c := s.Call()
	if err := c.Set(t.Context(), "last", 1); err != nil {
		t.Fatal(err)
	}
	if err := c.Set(t.Context(), "last", 2); err != nil {
		t.Errorf("the same key again: %v", err)
	}
	if err := c.Set(t.Context(), "one-more", 1); !errors.Is(err, errTooMany) {
		t.Errorf("one more: %v", err)
	}
	c.Done()
	if err := s.Finish(t.Context(), noLog); err != nil {
		t.Fatal(err)
	}
	next := run(dir, "next")
	if err := next.Set(t.Context(), "k1", 1); err != nil {
		t.Errorf("a stored key: %v", err)
	}
	if err := next.Set(t.Context(), "one-more", 1); !errors.Is(err, errTooMany) {
		t.Errorf("one more than stored: %v", err)
	}
}

// A damaged file and one of a newer version stop the run; they are not replaced.
func TestBadFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	text := strings.Repeat("not a database ", 100)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := run(dir, "r").Get(t.Context(), "k"); err == nil {
		t.Error("a damaged file was read")
	}
	s := run(dir, "r")
	s.pending["k"] = Entry{Value: "x"}
	if err := s.Finish(t.Context(), noLog); err == nil || !strings.Contains(err.Error(), "the state was not saved") {
		t.Errorf("a damaged file was written: %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != text {
		t.Error("the damaged file was changed")
	}

	dir = t.TempDir()
	store(t, dir, "r", "k", 1)
	db, err := open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), "PRAGMA user_version = 2"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if _, _, err := run(dir, "r").Get(t.Context(), "k"); !errors.Is(err, ErrNewer) {
		t.Errorf("a newer file: %v", err)
	}
}

func BenchmarkGetSet(b *testing.B) {
	dir := b.TempDir()
	b.ReportAllocs()
	for b.Loop() {
		s := run(dir, "r")
		if _, _, err := s.Get(b.Context(), "k"); err != nil {
			b.Fatal(err)
		}
		if err := s.Set(b.Context(), "k", 1); err != nil {
			b.Fatal(err)
		}
		if err := s.Finish(b.Context(), noLog); err != nil {
			b.Fatal(err)
		}
	}
}

// Several values are set all or not at all, and the limit counts them together.
func TestSetAll(t *testing.T) {
	dir := t.TempDir()
	s := run(dir, "r")
	if err := s.SetAll(t.Context(), []Setting{{"a", 1}, {"b c", 2}}); err == nil || !strings.HasPrefix(err.Error(), "values[1]: ") {
		t.Errorf("a wrong key: %v", err)
	}
	if get(t, s, "a") != nil {
		t.Error("the first value counts although the second was refused")
	}
	many := make([]Setting, MaxKeys+1)
	for i := range many {
		many[i] = Setting{fmt.Sprintf("k%d", i), i}
	}
	if err := s.SetAll(t.Context(), many); !errors.Is(err, errTooMany) {
		t.Errorf("too many: %v", err)
	}
	if err := s.SetAll(t.Context(), many[1:]); err != nil {
		t.Errorf("the last allowed one: %v", err)
	}

	store(t, dir, "first", "old", "x")
	s = run(dir, "r2")
	if err := s.Set(t.Context(), "new", "y"); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetAll(t.Context(), []string{"old", "new", "none", "old"})
	if err != nil || len(got) != 2 || got["old"].Value != "x" || got["new"].Value != "y" {
		t.Errorf("got %v, %v", got, err)
	}
	// Each key read counts for the comparison at the end.
	store(t, dir, "other", "none", 1)
	if err := s.Set(t.Context(), "none", 2); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(t.Context(), noLog); err == nil || !strings.Contains(err.Error(), `"none" was changed by run other`) {
		t.Errorf("changed meanwhile: %v", err)
	}
}
