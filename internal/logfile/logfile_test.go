package logfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRotate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "runnel.log")
	l, err := Open(path, 20, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"first line\n", "second\n", "third line\n", "fourth\n"} {
		if _, err := l.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	// 11 + 7 = 18 bytes fit into 20; "third line" would exceed them and starts a new file.
	if got := read(t, path); got != "third line\nfourth\n" {
		t.Errorf("current %q", got)
	}
	if got := read(t, path+".1"); got != "first line\nsecond\n" {
		t.Errorf("old %q", got)
	}

	// Reopening appends and counts the existing size; the older .1 is replaced.
	l, err = Open(path, 20, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Write([]byte("fifth\n")); err != nil {
		t.Fatal(err)
	}
	_ = l.Close()
	if got := read(t, path); got != "fifth\n" || read(t, path+".1") != "third line\nfourth\n" {
		t.Errorf("after reopening: %q, old %q", got, read(t, path+".1"))
	}
	// A line longer than the limit is written whole.
	l, _ = Open(path, 4, 1)
	_, _ = l.Write([]byte(strings.Repeat("x", 10)))
	_ = l.Close()
	if got := read(t, path); got != strings.Repeat("x", 10) {
		t.Errorf("long line %q", got)
	}
	if _, err := l.Write([]byte("x")); err == nil {
		t.Error("write after close")
	}
}

// Several old files are kept: .1 is the newest, the oldest beyond keep is removed (S71).
func TestRotateKeep(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runnel.log")
	l, err := Open(path, 10, 3)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"line A\n", "line B\n", "line C\n", "line D\n", "line E\n"} {
		if _, err := l.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	_ = l.Close()
	for suffix, want := range map[string]string{"": "line E\n", ".1": "line D\n", ".2": "line C\n", ".3": "line B\n"} {
		if got := read(t, path+suffix); got != want {
			t.Errorf("%s: %q, want %q", suffix, got, want)
		}
	}
	if _, err := os.Stat(path + ".4"); !os.IsNotExist(err) {
		t.Errorf(".4: %v", err)
	}
}

// A file that cannot be rotated goes on growing: no line is lost, and no old file. Once
// it can be rotated again, it is.
func TestRotateFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runnel.log")
	// Folders with content in the way: a file cannot be renamed to them.
	block := func(p string) {
		if err := os.MkdirAll(filepath.Join(p, "x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	l, err := Open(path, 10, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	write := func(line string) {
		t.Helper()
		if n, err := l.Write([]byte(line)); err != nil || n != len(line) {
			t.Fatalf("%q: %d %v", line, n, err)
		}
	}
	write("line A\n")
	write("line B\n")
	for _, p := range []string{path + ".next", path + ".2"} {
		block(p)
		l.retry = time.Time{}
		write("line C\n")
		write("line D\n") // not tried again at once
		if got := read(t, path); !strings.HasSuffix(got, "line C\nline D\n") || !strings.HasPrefix(got, "line B\n") || read(t, path+".1") != "line A\n" {
			t.Fatalf("%s in the way: %q, old %q", filepath.Base(p), got, read(t, path+".1"))
		}
		if err := os.RemoveAll(p); err != nil {
			t.Fatal(err)
		}
	}
	l.retry = time.Time{}
	write("line E\n")
	if read(t, path) != "line E\n" || !strings.HasPrefix(read(t, path+".1"), "line B\n") || read(t, path+".2") != "line A\n" {
		t.Errorf("rotated: %q, %q, %q", read(t, path), read(t, path+".1"), read(t, path+".2"))
	}
}
