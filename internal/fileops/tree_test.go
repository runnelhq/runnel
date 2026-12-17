package fileops

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// dirFS is a FS over a local folder for the tests; paths are relative to it.
type dirFS struct{ root string }

func (d dirFS) abs(p string) string                  { return filepath.Join(d.root, filepath.FromSlash(p)) }
func (d dirFS) Stat(p string) (fs.FileInfo, error)   { return os.Stat(d.abs(p)) }
func (d dirFS) Lstat(p string) (fs.FileInfo, error)  { return os.Lstat(d.abs(p)) }
func (d dirFS) MkdirAll(dir string) error            { return os.MkdirAll(d.abs(dir), 0o750) }
func (d dirFS) Remove(p string) error                { return os.Remove(d.abs(p)) }
func (d dirFS) RemoveDir(p string) error             { return os.Remove(d.abs(p)) }
func (d dirFS) Rename(from, to string, _ bool) error { return os.Rename(d.abs(from), d.abs(to)) }
func (d dirFS) ReadDir(dir string) ([]fs.FileInfo, error) {
	entries, err := os.ReadDir(d.abs(dir))
	if err != nil {
		return nil, err
	}
	out := make([]fs.FileInfo, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	return out, nil
}

func newTree(t *testing.T, files ...string) (*Tree, string) {
	t.Helper()
	root := t.TempDir()
	for _, f := range files {
		p := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(f), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return &Tree{FS: dirFS{root}}, root
}

func TestFind(t *testing.T) {
	tr, _ := newTree(t, "in/a.csv", "in/B.CSV", "in/c.txt", "in/sub/d.csv")
	got, err := tr.Match("in/*.csv")
	if err != nil || !reflect.DeepEqual(got, []string{"in/a.csv"}) {
		t.Errorf("case-sensitive: %v %v", got, err)
	}
	tr.Caps.FoldCase = true
	got, err = tr.Match("in/*.csv")
	if err != nil || !reflect.DeepEqual(got, []string{"in/B.CSV", "in/a.csv"}) {
		t.Errorf("FoldCase: %v %v", got, err)
	}
	if got, err := tr.Match("missing/*.csv"); err != nil || len(got) != 0 {
		t.Errorf("missing folder: %v %v", got, err)
	}
	if _, err := tr.Find("in/*", false, 3); err == nil || err.Error() != `more than 3 entries match "in/*"; narrow the pattern` {
		t.Errorf("limit without Where: %v", err)
	}
	if got, err := tr.Find("in/*", false, 0); err != nil || len(got) != 4 {
		t.Errorf("no limit: %d %v", len(got), err)
	}
	if _, err := tr.Find(" ", true, 0); err == nil {
		t.Error("empty path accepted")
	}
	if _, err := tr.Find("in/[", true, 0); err == nil {
		t.Error("invalid pattern accepted")
	}
}

func TestListAndMkdir(t *testing.T) {
	tr, _ := newTree(t, "in/a.csv", "in/sub/b.csv")
	tr.Where = " here"
	got, err := tr.List(context.Background(), "in", "*", true, "files", 0)
	if err != nil || len(got) != 2 || got[1].(map[string]any)["path"] != "in/sub/b.csv" {
		t.Errorf("List: %v %v", got, err)
	}
	if _, err := tr.List(context.Background(), "in", "*", true, "all", 2); err == nil {
		t.Error("limit not applied")
	}
	if _, err := tr.List(context.Background(), "none", "*", false, "all", 0); err == nil || err.Error() != `folder "none" does not exist here` {
		t.Errorf("missing folder: %v", err)
	}
	if created, err := tr.Mkdir("out/x", "out/x"); !created || err != nil {
		t.Errorf("Mkdir: %v %v", created, err)
	}
	if created, err := tr.Mkdir("out/x", "out/x"); created || err != nil {
		t.Errorf("Mkdir existing: %v %v", created, err)
	}
	if _, err := tr.Mkdir("in/a.csv", "in/a.csv"); err == nil {
		t.Error("Mkdir over a file accepted")
	}
}

func TestMoveAndRemove(t *testing.T) {
	tr, root := newTree(t, "in/a.csv", "in/b.csv", "done/b.csv", "tree/x/y.txt")
	found, err := tr.Find("in/*.csv", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tr.Targets(found, "in/*.csv", "done", "", "move"); err == nil {
		t.Error("existing target accepted without ifExists")
	}
	pairs, err := tr.Targets(found, "in/*.csv", "done", "skip", "move")
	if err != nil || len(pairs) != 2 || pairs[0].To != "done/a.csv" {
		t.Fatalf("Targets: %v %v", pairs, err)
	}
	if err := tr.Move(pairs[0], "skip"); err != nil {
		t.Error(err)
	}
	if err := tr.Move(pairs[1], "skip"); !errors.Is(err, ErrSkipped) {
		t.Errorf("skip: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "done", "a.csv")); err != nil {
		t.Error(err)
	}
	if err := tr.Move(MovePair{From: "tree", To: "tree/x/tree", Dir: true}, ""); err == nil {
		t.Error("move into itself accepted")
	}
	info, _ := tr.Stat("tree")
	if err := tr.RemoveAll(context.Background(), "tree", info); err != nil {
		t.Error(err)
	}
	if info, err := tr.Stat("tree"); info != nil || err != nil {
		t.Errorf("tree still there: %v %v", info, err)
	}
}

func TestKind(t *testing.T) {
	for in, want := range map[string]string{"": "any", "all": "any", "files": "file", "folders": "folder"} {
		if got, err := KindOf(in); got != want || err != nil {
			t.Errorf("KindOf(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := KindOf("links"); err == nil {
		t.Error("invalid include accepted")
	}
	if KindNames("file", 2) != "files" || KindNames("any", 3) != "files or folders" || KindNames("folder", 1) != "folder" {
		t.Error("KindNames")
	}
	for _, n := range []string{"", ".", "..", "a/b", `a\b`} {
		if SafeName(n) {
			t.Errorf("SafeName(%q)", n)
		}
	}
}

func TestOSPaths(t *testing.T) {
	_, root := newTree(t, "in/a.csv", "in/b.txt", "tree/x.txt")
	// dirFS without a root takes the paths as they are.
	tr := &Tree{FS: dirFS{}, Caps: Caps{OSPaths: true}}
	in := filepath.Join(root, "in")
	got, err := tr.Match(filepath.Join(in, "*.csv"))
	if want := []string{filepath.Join(in, "a.csv")}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Match = %v %v, want %v", got, err, want)
	}
	found, err := tr.Find(filepath.Join(in, "a.csv"), false, 0)
	if err != nil {
		t.Fatal(err)
	}
	// A target ending with the separator of the system is a folder.
	pairs, err := tr.Targets(found, filepath.Join(in, "a.csv"), filepath.Join(root, "out")+string(filepath.Separator), "", "move")
	if want := filepath.Join(root, "out", "a.csv"); err != nil || pairs[0].To != want {
		t.Fatalf("Targets = %v %v, want %s", pairs, err, want)
	}
	if err := tr.Move(pairs[0], ""); err != nil {
		t.Error(err)
	}
	tree := filepath.Join(root, "tree")
	if err := tr.Move(MovePair{From: tree, To: filepath.Join(tree, "sub"), Dir: true}, ""); err == nil {
		t.Error("move into itself accepted")
	}
	if tr.within(tree+"2", tree) || tr.within(tree, tree) || !tr.within(filepath.Join(tree, "a", "b"), tree) {
		t.Error("within")
	}
}

// prefixFS has folders only through what is in them, like S3: MkdirAll does nothing.
type prefixFS struct {
	dirFS
	made []string
}

func (p *prefixFS) MkdirAll(string) error { return nil }
func (p *prefixFS) MakeDir(dir string) error {
	p.made = append(p.made, dir)
	return p.dirFS.MkdirAll(dir)
}

// Mkdir creates an empty folder with MakeDir where the file system has it.
func TestMkdirDirMaker(t *testing.T) {
	tr, root := newTree(t, "in/a.csv")
	p := &prefixFS{dirFS: dirFS{root}}
	tr.FS = p
	if created, err := tr.Mkdir("out/x", "out/x"); !created || err != nil || !reflect.DeepEqual(p.made, []string{"out/x"}) {
		t.Errorf("Mkdir: %v %v %v", created, err, p.made)
	}
	if created, err := tr.Mkdir("in", "in"); created || err != nil || len(p.made) != 1 {
		t.Errorf("existing folder: %v %v %v", created, err, p.made)
	}
}
