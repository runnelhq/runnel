package atomicfile

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func content(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func onlyFile(t *testing.T, dir, name string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != name {
		t.Errorf("files in the folder: %v, want only %s", entries, name)
	}
}

func TestCommitAndDiscard(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "a.csv")
	if err := Write(name, []byte("one")); err != nil {
		t.Fatal(err)
	}
	f, err := Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("half"); err != nil {
		t.Fatal(err)
	}
	if got := content(t, name); got != "one" {
		t.Errorf("before Commit: %q", got)
	}
	f.Discard()
	onlyFile(t, dir, "a.csv")
	if got := content(t, name); got != "one" {
		t.Errorf("after Discard: %q", got)
	}
	if err := Write(name, []byte("two")); err != nil || content(t, name) != "two" {
		t.Errorf("replaced: %q %v", content(t, name), err)
	}
	onlyFile(t, dir, "a.csv")
}

// A target that cannot be replaced leaves no temporary file.
func TestCommitFails(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Write(filepath.Join(dir, "sub"), []byte("x")); err == nil {
		t.Error("a folder was replaced")
	}
	onlyFile(t, dir, "sub")
	if err := Write(filepath.Join(dir, "none", "a"), nil); err == nil {
		t.Error("no error without the folder")
	}
}

// Replacing keeps the permissions; a new file gets those of any new file.
func TestPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no permission bits")
	}
	dir := t.TempDir()
	other := filepath.Join(dir, "other")
	if err := os.WriteFile(other, nil, 0o666); err != nil { //nolint:gosec // to compare with
		t.Fatal(err)
	}
	mode := func(name string) fs.FileMode {
		t.Helper()
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		return info.Mode().Perm()
	}
	name := filepath.Join(dir, "a.csv")
	if err := Write(name, nil); err != nil || mode(name) != mode(other) {
		t.Errorf("new file: %v %v, want %v", mode(name), err, mode(other))
	}
	for _, want := range []fs.FileMode{0o664, 0o600} {
		if err := os.Chmod(name, want); err != nil {
			t.Fatal(err)
		}
		if err := Write(name, nil); err != nil || mode(name) != want {
			t.Errorf("replaced: %v %v, want %v", mode(name), err, want)
		}
	}
}

// Under Windows, a reader keeps the file from being replaced; Commit waits for it.
func TestCommitWaitsForReader(t *testing.T) {
	name := filepath.Join(t.TempDir(), "a.csv")
	if err := Write(name, []byte("one")); err != nil {
		t.Fatal(err)
	}
	reader, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(200*time.Millisecond, func() { _ = reader.Close() })
	if err := Write(name, []byte("two")); err != nil || content(t, name) != "two" {
		t.Errorf("%q %v", content(t, name), err)
	}
}
