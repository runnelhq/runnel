package file

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/actions/actiontest"
	"github.com/runnelhq/runnel/internal/fileops"
)

func TestMove(t *testing.T) {
	dir := t.TempDir()
	tree(t, dir, map[string]string{"in/a.csv": "A", "in/b.csv": "B", "in/sub/x.txt": "X", "archive/b.csv": "old"})
	archive := filepath.Join(dir, "archive")

	_, err := run(t, moveDefinition, map[string]any{"source": filepath.Join(dir, "in", "*.csv"), "target": archive})
	if err == nil || !strings.Contains(err.Error(), "already exists (set ifExists: replace or skip)") {
		t.Fatalf("err = %v", err)
	}
	if !present(filepath.Join(dir, "in", "a.csv")) {
		t.Fatal("a.csv was moved although b.csv conflicts")
	}
	// skip: b.csv stays in both places, a.csv is moved.
	got, err := run(t, moveDefinition, map[string]any{"source": filepath.Join(dir, "in", "*.csv"), "target": archive, "ifExists": "skip"})
	if err != nil || names(got) != "a.csv" || !present(filepath.Join(dir, "in", "b.csv")) || read(t, filepath.Join(archive, "b.csv")) != "old" {
		t.Fatalf("skip: got %v, %v", got, err)
	}
	tree(t, dir, map[string]string{"in/a.csv": "A"})
	got, err = run(t, moveDefinition, map[string]any{"source": filepath.Join(dir, "in", "*.csv"), "target": archive, "ifExists": "replace"})
	if err != nil || names(got) != "a.csv,b.csv" {
		t.Fatalf("got %v, %v", got, err)
	}
	if present(filepath.Join(dir, "in", "a.csv")) || read(t, filepath.Join(archive, "b.csv")) != "B" {
		t.Error("files not moved")
	}

	// A folder is moved (renamed) as a whole.
	if _, err := run(t, moveDefinition, map[string]any{"source": filepath.Join(dir, "in", "sub"), "target": filepath.Join(dir, "moved")}); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(dir, "moved", "x.txt")) != "X" || present(filepath.Join(dir, "in", "sub")) {
		t.Error("folder not moved")
	}
	if _, err := run(t, moveDefinition, map[string]any{"source": filepath.Join(dir, "moved"), "target": filepath.Join(dir, "moved", "x")}); err == nil || !strings.Contains(err.Error(), "into itself") {
		t.Errorf("into itself: %v", err)
	}
	actiontest.ConfigError(t, moveDefinition, map[string]any{"target": "x"}, `missing required field "source"`)
}

// move checks the target once more when it moves: things may have changed since
// the check of all pairs (e.g. another program writes the target in between).
func TestMoveTargetExists(t *testing.T) {
	dir := t.TempDir()
	tree(t, dir, map[string]string{"a.csv": "A", "out/a.csv": "old", "folder/a.csv/x": "X"})
	src := filepath.Join(dir, "a.csv")
	ctx := context.Background()
	movePath := func(ctx context.Context, src, dst, ifExists string) error {
		return move(ctx, local(), fileops.MovePair{From: src, To: dst}, ifExists)
	}

	if err := movePath(ctx, src, filepath.Join(dir, "folder", "a.csv"), "replace"); err == nil || !strings.Contains(err.Error(), "already exists as a folder") {
		t.Errorf("folder: %v", err)
	}
	if err := movePath(ctx, src, filepath.Join(dir, "out", "a.csv"), ""); err == nil || !strings.Contains(err.Error(), "set ifExists: replace or skip") {
		t.Errorf("fail: %v", err)
	}
	if err := movePath(ctx, src, filepath.Join(dir, "out", "a.csv"), "skip"); !errors.Is(err, errSkipped) || !present(src) {
		t.Errorf("skip: %v", err)
	}
	if err := movePath(ctx, src, filepath.Join(dir, "out", "a.csv"), "replace"); err != nil || present(src) || read(t, filepath.Join(dir, "out", "a.csv")) != "A" {
		t.Errorf("replace: %v", err)
	}
	if err := movePath(ctx, src, filepath.Join(dir, "new", "a.csv"), ""); err == nil || !strings.Contains(err.Error(), "cannot move") {
		t.Errorf("missing source: %v", err)
	}
}
