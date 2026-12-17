package file

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/fileops"
)

// Dest writes via a temporary file: ifExists decides about an existing file, a folder of
// the name always fails, a failed fill leaves nothing behind.
func TestDest(t *testing.T) {
	dir := t.TempDir()
	tree(t, dir, map[string]string{"old.txt": "old", "folder/x": "x"})
	fill := func(text string) func(io.Writer) error {
		return func(w io.Writer) error { _, err := io.WriteString(w, text); return err }
	}
	modified := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	d := Dest{Path: filepath.Join(dir, "sub", "new.txt"), Verb: "copy", Source: "src", Modified: modified}
	if err := d.Write(fill("new")); err != nil || read(t, d.Path) != "new" {
		t.Fatalf("new file: %v", err)
	}
	if info, _ := os.Stat(d.Path); !info.ModTime().Equal(modified) {
		t.Errorf("modified = %v", info.ModTime())
	}
	d.Path = filepath.Join(dir, "old.txt")
	if err := d.Write(fill("x")); err == nil || !strings.Contains(err.Error(), "set ifExists: replace or skip") {
		t.Errorf("fail: %v", err)
	}
	d.IfExists = "skip"
	if err := d.Write(fill("x")); !errors.Is(err, fileops.ErrSkipped) || read(t, d.Path) != "old" {
		t.Errorf("skip: %v", err)
	}
	d.IfExists = "replace"
	if err := d.Write(fill("replaced")); err != nil || read(t, d.Path) != "replaced" {
		t.Errorf("replace: %v", err)
	}
	d.Path = filepath.Join(dir, "folder")
	if err := d.Write(fill("x")); err == nil || err.Error() != fmt.Sprintf("cannot copy %q to %q: a folder with this name exists", "src", d.Path) {
		t.Errorf("folder: %v", err)
	}
	d.Path = filepath.Join(dir, "broken.txt")
	if err := d.Write(func(io.Writer) error { return errors.New("broken") }); err == nil || err.Error() != "broken" {
		t.Errorf("fill error: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") || e.Name() == "broken.txt" {
			t.Errorf("left behind: %s", e.Name())
		}
	}
}
