package history

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// newHistory returns the file of a history with one run.
func newHistory(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	s, err := Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	addRun(t, s, "before")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, FileName)
}

func addRun(t *testing.T, s *Store, id string) {
	t.Helper()
	run := Run{ID: id, Path: "a.workflow.yaml", Kind: "workflow", Status: "succeeded", Started: time.Now()}
	if err := s.Update(t.Context(), func(tx *Tx) error { return tx.PutRun(t.Context(), run) }); err != nil {
		t.Fatal(err)
	}
}

func setFormat(t *testing.T, path string, format int) {
	t.Helper()
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(t.Context(), fmt.Sprintf("DELETE FROM runs; PRAGMA user_version = %d", format)); err != nil {
		t.Fatal(err)
	}
}

func runCount(t *testing.T, path string) int {
	t.Helper()
	s, err := Open(t.Context(), filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	list, err := s.Find(t.Context(), Filter{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	return len(list)
}

func checkNoCopy(t *testing.T, b *Backup) {
	t.Helper()
	if _, err := os.Stat(b.Copy); !os.IsNotExist(err) {
		t.Errorf("the copy is still there: %v", err)
	}
}

func TestBackupRestore(t *testing.T) {
	path := newHistory(t)
	if err := os.WriteFile(path+".before-update", []byte("of an interrupted update"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := BackupFile(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	setFormat(t, path, Format()+1)
	if restored, err := b.Restore(t.Context()); err != nil || !restored {
		t.Fatalf("restored %v, %v", restored, err)
	}
	checkNoCopy(t, b)
	if n := runCount(t, path); n != 1 {
		t.Errorf("%d runs after the way back, want 1", n)
	}
}

// What is still in the write-ahead log is in the copy, and a log left behind by the newer
// version does not get into the restored file.
func TestBackupWriteAheadLog(t *testing.T) {
	path := newHistory(t)
	s, err := Open(t.Context(), filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	addRun(t, s, "in-log")
	b, err := BackupFile(t.Context(), path) // while another connection keeps the log
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	setFormat(t, path, Format()+1)
	if err := os.WriteFile(path+"-wal", []byte("left behind"), 0o600); err != nil {
		t.Fatal(err)
	}
	if restored, err := b.Restore(t.Context()); err != nil || !restored {
		t.Fatalf("restored %v, %v", restored, err)
	}
	if n := runCount(t, path); n != 2 {
		t.Errorf("%d runs, want 2", n)
	}
}

// A file whose format is as before keeps its newer runs.
func TestBackupNotNeeded(t *testing.T) {
	path := newHistory(t)
	b, err := BackupFile(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(t.Context(), filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	addRun(t, s, "after")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if restored, err := b.Restore(t.Context()); err != nil || restored {
		t.Errorf("restored %v, %v", restored, err)
	}
	checkNoCopy(t, b)
	if n := runCount(t, path); n != 2 {
		t.Errorf("%d runs, want 2", n)
	}
}

func TestBackupFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if _, err := BackupFile(t.Context(), path); err == nil {
		t.Error("copied a missing file")
	}
	if files, _ := os.ReadDir(filepath.Dir(path)); len(files) != 0 {
		t.Errorf("left: %v", files)
	}
}
