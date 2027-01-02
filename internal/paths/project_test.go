package paths

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
)

func TestProjectKey(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(wd, "Sales")
	if runtime.GOOS == "windows" {
		want = strings.ToLower(want)
	}
	for _, dir := range []string{"Sales", filepath.Join(wd, "Sales"), wd + "/x/../Sales/"} {
		if key, err := ProjectKey(dir); err != nil || key != want {
			t.Errorf("%s: key %q %v, want %q", dir, key, err, want)
		}
	}
}

func TestSameProject(t *testing.T) {
	a := filepath.Join(t.TempDir(), "Sales")
	if !SameProject(a, a) || SameProject(a, a+"2") {
		t.Error("the same folder is not found, or another one is")
	}
	if got := SameProject(a, strings.ToUpper(a)); got != (runtime.GOOS == "windows") {
		t.Errorf("other case: same project %v", got)
	}
}

// Hidden entries and links are left out; fn gets everything else, also errors, and may
// end the walk.
func TestWalkProject(t *testing.T) {
	link := func(name string) *fstest.MapFile { return &fstest.MapFile{Mode: fs.ModeSymlink, Data: []byte(name)} }
	fsys := fstest.MapFS{"project.yaml": {}, ".env": {}, ".git/config.yaml": {}, "a/b.yaml": {}, "a/.hidden/c.yaml": {},
		"a/link.yaml": link("b.yaml"), "z/d.yaml": {}}
	var got []string
	if err := WalkProject(fsys, func(p string, _ fs.DirEntry, err error) error {
		got = append(got, p)
		return err
	}); err != nil || strings.Join(got, " ") != ". a a/b.yaml project.yaml z z/d.yaml" {
		t.Errorf("walked %v, %v", got, err)
	}
	got = nil
	if err := WalkProject(fsys, func(p string, _ fs.DirEntry, _ error) error {
		got = append(got, p)
		if p == "a" {
			return fs.SkipAll
		}
		return nil
	}); err != nil || len(got) != 2 {
		t.Errorf("ended after %v, %v", got, err)
	}
	if err := WalkProject(os.DirFS(filepath.Join(t.TempDir(), "missing")), func(_ string, _ fs.DirEntry, err error) error { return err }); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing folder: %v", err)
	}
}
