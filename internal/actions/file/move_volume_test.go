package file

import (
	"path/filepath"
	"testing"
)

// TestMoveAcrossVolumes (W29, in part): across drives (and on Windows to a share)
// file.move cannot rename; it copies and then deletes the source, for files and
// folders. The other volume comes from otherVolume; without one the test is skipped.
func TestMoveAcrossVolumes(t *testing.T) {
	for name, target := range otherVolumes(t) {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			tree(t, dir, map[string]string{"in/a.csv": "A", "in/b.csv": "B", "in/sub/x.txt": "X"})
			tree(t, target, map[string]string{"b.csv": "old"})

			got, err := run(t, moveDefinition, map[string]any{"source": filepath.Join(dir, "in", "*.csv"), "target": target, "ifExists": "replace"})
			if err != nil || names(got) != "a.csv,b.csv" {
				t.Fatalf("got %v, %v", got, err)
			}
			if present(filepath.Join(dir, "in", "a.csv")) || present(filepath.Join(dir, "in", "b.csv")) {
				t.Error("the sources were not deleted")
			}
			if read(t, filepath.Join(target, "a.csv")) != "A" || read(t, filepath.Join(target, "b.csv")) != "B" {
				t.Error("files not moved")
			}

			// A folder is copied with its content, then deleted.
			if _, err := run(t, moveDefinition, map[string]any{"source": filepath.Join(dir, "in", "sub"), "target": filepath.Join(target, "sub")}); err != nil {
				t.Fatal(err)
			}
			if present(filepath.Join(dir, "in", "sub")) || read(t, filepath.Join(target, "sub", "x.txt")) != "X" {
				t.Error("folder not moved")
			}
		})
	}
}
