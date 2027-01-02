package history

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// makeFile creates the file of a history with the statements, without Open.
func makeFile(t *testing.T, stmts string) (dir string) {
	t.Helper()
	dir = t.TempDir()
	db, err := sql.Open("sqlite", dsn(filepath.Join(dir, FileName)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(stmts); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}

// The file of a history that is a database, but not (or only in part) that of a history:
// Open names the file instead of failing later with the first run.
func TestOpenIncomplete(t *testing.T) {
	const version = "; PRAGMA user_version = 1"
	for name, stmts := range map[string]string{
		"no tables":                 "CREATE TABLE other (a)" + version,
		"no sign of life":           "CREATE TABLE runs (id TEXT, trigger TEXT, parent_id TEXT)" + version,
		"table of another program":  "CREATE TABLE runs (a)",
		"stale run cannot be ended": migrations[0] + version + `; INSERT INTO runs (id, path, kind, status, started, heartbeat, data) VALUES ('a', '', '', 'running', 0, 0, ''); CREATE TRIGGER no BEFORE UPDATE ON runs BEGIN SELECT RAISE(ABORT, 'refused'); END`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := makeFile(t, stmts)
			s, err := Open(t.Context(), dir)
			if err == nil {
				_ = s.Close()
				t.Fatal("no error")
			}
			if !strings.HasPrefix(err.Error(), "cannot open the history "+filepath.Join(dir, FileName)) {
				t.Errorf("error %v", err)
			}
		})
	}
}

// An empty file, e.g. after a full disk, becomes a new history.
func TestOpenEmptyFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := open(t, dir)
	putRunning(t, s, "a")
	if list, err := s.List(t.Context(), 10); err != nil || len(list) != 1 {
		t.Errorf("%v, %v", list, err)
	}
}

// A file that lost its end, e.g. after a power failure: an error, whether it shows when the
// file is opened or when its runs are read – never a list without the lost runs.
func TestTruncatedFile(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	const n = 200
	for i := range n {
		if err := s.PutRun(t.Context(), Run{ID: fmt.Sprintf("r%03d", i), Status: "success", Started: time.Now(), Data: []byte(strings.Repeat("x", 2000))}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, FileName)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, info.Size()/2); err != nil {
		t.Fatal(err)
	}
	s, err = Open(t.Context(), dir)
	if err != nil {
		return
	}
	defer func() { _ = s.Close() }()
	if list, err := s.List(t.Context(), n); err == nil {
		t.Errorf("%d of %d runs without an error", len(list), n)
	}
}

// Where the file cannot be made, Open says so and leaves no temporary file.
func TestOpenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	dir := t.TempDir()
	if s, err := Open(ctx, dir); err == nil {
		_ = s.Close()
		t.Fatal("no error")
	} else if !strings.Contains(err.Error(), "cannot create the history "+filepath.Join(dir, FileName)) {
		t.Errorf("error %v", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Errorf("files left: %v %v", files, err)
	}
	// The next start makes it.
	_ = open(t, dir)
}

// Writing that fails in the middle of a change (here by triggers, in practice a full disk)
// is reported, and nothing of the change stays.
func TestWriteFails(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	for _, id := range []string{"a", "b"} {
		putRunning(t, s, id)
	}
	refuse := func(name, on string) {
		t.Helper()
		if _, err := s.db.Exec("CREATE TRIGGER " + name + " BEFORE " + on + " BEGIN SELECT RAISE(ABORT, 'refused'); END"); err != nil {
			t.Fatal(err)
		}
	}
	refused := func(what string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "refused") {
			t.Errorf("%s: %v", what, err)
		}
	}
	// The second line fails, and trimming a long log.
	refuse("line", "INSERT ON log WHEN NEW.seq = 2")
	refused("log", s.AddLog(ctx, "a", []LogLine{{Seq: 1, Message: "one"}, {Seq: 2, Message: "two"}}))
	if err := s.AddLog(ctx, "b", []LogLine{{Seq: 1, Message: "one"}}); err != nil {
		t.Fatal(err)
	}
	refuse("trim", "DELETE ON log")
	refused("trim", s.AddLog(ctx, "b", []LogLine{{Seq: MaxLogLines + 1, Message: "last"}}))
	for id, want := range map[string]int{"a": 0, "b": 1} {
		if d, ok, err := s.Get(ctx, id); err != nil || !ok || len(d.Log) != want {
			t.Errorf("%s: %d lines, want %d; %v", id, len(d.Log), want, err)
		}
	}
	// The sign of life of the second run fails.
	refuse("beat", "UPDATE ON runs WHEN NEW.id = 'b'")
	refused("beat", s.Beat(ctx, []string{"a", "b"}))
	// Removing old runs: the run stays and is not counted.
	if err := s.PutRun(ctx, Run{ID: "0", Status: "success", Started: time.Now().AddDate(-1, 0, 0), Data: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	refuse("prune", "DELETE ON runs")
	n, err := s.Prune(ctx, 30, 100, time.Now())
	refused("prune", err)
	if list, err := s.List(ctx, 10); n != 0 || err != nil || len(list) != 3 {
		t.Errorf("%d removed, %d left, %v", n, len(list), err)
	}
}

// Tables that are gone are errors of a run, not a run without actions.
func TestNodesMissing(t *testing.T) {
	s := open(t, t.TempDir())
	putRunning(t, s, "a")
	if _, err := s.db.Exec(`DROP TABLE nodes`); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Get(t.Context(), "a"); err == nil || ok {
		t.Errorf("%v %v", ok, err)
	}
	if _, err := s.db.Exec(`UPDATE runs SET started = 'x'`); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Get(t.Context(), "a"); err == nil || ok {
		t.Errorf("run of the wrong type: %v %v", ok, err)
	}
}

// Without a home folder there is no place for the histories.
func TestDefaultBaseNoHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Setenv("LOCALAPPDATA", "")
	} else {
		t.Setenv("XDG_STATE_HOME", "")
		t.Setenv("HOME", "")
	}
	if base, err := DefaultBase(); err == nil {
		t.Errorf("base %q", base)
	}
}
