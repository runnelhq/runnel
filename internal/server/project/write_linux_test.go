package project

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// TestWriteFileFails: a write that ends in the middle, as on a full disk, keeps the old file
// and leaves no temporary file. A limit for the size of files stands in for the full disk.
func TestWriteFileFails(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	f := &Folder{Root: root}
	if err := f.WriteFile("a.yaml", []byte("old")); err != nil {
		t.Fatal(err)
	}
	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 4096, Max: old.Max}); err != nil {
		t.Fatal(err)
	}
	err = f.WriteFile("a.yaml", make([]byte, 10000))
	if e := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &old); e != nil {
		t.Fatal(e)
	}
	if err == nil {
		t.Fatal("the write succeeded, want an error")
	}
	entries, _ := os.ReadDir(dir)
	data, _ := os.ReadFile(filepath.Join(dir, "a.yaml"))
	if len(entries) != 1 || string(data) != "old" {
		t.Errorf("%d files, content %q, want only the old file", len(entries), data)
	}
}
