package transfer

import (
	"bytes"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/msgraph"
)

// The file system of a library: new files, times, what cannot be deleted, and errors.
func TestGraphFS(t *testing.T) {
	g := newGraphServer(t)
	writeFile(t, g.root, "in/a.csv", "a")
	f := graphSession(t, g)

	if err := f.Create("in/new.csv", strings.NewReader("new")); err != nil || read(t, g.root, "in/new.csv") != "new" {
		t.Errorf("create: %v", err)
	}
	if err := f.Create("in/a.csv", strings.NewReader("other")); err == nil || !strings.Contains(err.Error(), "nameAlreadyExists") || read(t, g.root, "in/a.csv") != "a" {
		t.Errorf("create existing: %v", err)
	}
	old := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	f.Chtimes("in/a.csv", old)
	if info, err := os.Stat(filepath.Join(g.root, "in", "a.csv")); err != nil || !info.ModTime().Equal(old) {
		t.Errorf("chtimes: %v %v", info, err)
	}
	info, err := f.Stat("in/a.csv")
	if err != nil || !info.ModTime().Equal(old) || info.Mode() != 0o644 || info.Sys() != nil {
		t.Errorf("stat: %+v %v", info, err)
	}
	var buf bytes.Buffer
	if err := f.Retrieve("in/missing.csv", &buf); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("retrieve missing: %v", err)
	}
	if err := f.Remove("/"); err == nil || !strings.Contains(err.Error(), "cannot delete the top folder") {
		t.Errorf("remove the top: %v", err)
	}
	if err := f.RemoveDir("in"); err == nil || !strings.Contains(err.Error(), "the folder is not empty") {
		t.Errorf("remove a folder with content: %v", err)
	}
	if err := f.RemoveDir("missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("remove a missing folder: %v", err)
	}
	if err := f.Rename("in/a.csv", "in/bad:name.csv", false); err == nil || !strings.Contains(err.Error(), "contains a character") {
		t.Errorf("rename to an invalid name: %v", err)
	}
	if err := f.Rename("in/missing.csv", "in/b.csv", false); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("rename a missing file: %v", err)
	}
	if err := f.Rename("in/a.csv", "nowhere/b.csv", false); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("rename into a missing folder: %v", err)
	}
}

// Graph not answering or failing is lost; a refusal is not.
func TestGraphLost(t *testing.T) {
	f := &graphFS{}
	for err, want := range map[error]bool{
		&msgraph.NetError{Err: errors.New("reset")}:           true,
		&msgraph.Error{Status: http.StatusServiceUnavailable}: true,
		&msgraph.Error{Status: http.StatusForbidden}:          false,
		errors.New("other"):                                   false,
	} {
		if got := f.Lost(err); got != want {
			t.Errorf("Lost(%v) = %v, want %v", err, got, want)
		}
	}
}

// An item that is neither file nor folder (e.g. a OneNote notebook) is irregular; without
// fileSystemInfo the time is that of the library.
func TestGraphInfo(t *testing.T) {
	mod := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	i := graphInfo{item: graphItem{Name: "Notes", LastModified: mod}}
	if i.Mode() != fs.ModeIrregular|0o644 || i.IsDir() || !i.ModTime().Equal(mod) {
		t.Errorf("%v %v %v", i.Mode(), i.IsDir(), i.ModTime())
	}
}
