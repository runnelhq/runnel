package transfer

import (
	"errors"
	"io/fs"
	"maps"
	"strings"
	"testing"
)

// foldFS is a server that ignores case and does not replace when renaming.
type foldFS struct {
	files map[string]string // name as written to content
	fail  func(op, from, to string) error
}

func (f *foldFS) find(p string) (string, bool) {
	for n := range f.files {
		if strings.EqualFold(n, p) {
			return n, true
		}
	}
	return "", false
}

func (f *foldFS) Stat(p string) (fs.FileInfo, error) {
	if _, ok := f.find(p); !ok {
		return nil, fs.ErrNotExist
	}
	return ftpInfo{name: p}, nil
}

func (f *foldFS) Remove(p string) error {
	if err := f.fail("remove", p, ""); err != nil {
		return err
	}
	n, _ := f.find(p)
	delete(f.files, n)
	return nil
}

func (f *foldFS) rename(from, to string) error {
	if err := f.fail("rename", from, to); err != nil {
		return err
	}
	n, ok := f.find(from)
	if !ok {
		return fs.ErrNotExist
	}
	if x, ok := f.find(to); ok && x != n {
		return fs.ErrExist
	}
	content := f.files[n]
	delete(f.files, n)
	f.files[to] = content
	return nil
}

// Whatever fails while a file is replaced, both files are there afterwards.
func TestReplaceFile(t *testing.T) {
	refused := errors.New("refused")
	for name, tt := range map[string]struct {
		from  string
		fail  func(op, from, to string) error
		files map[string]string
		err   string
	}{
		"replaced":     {from: "in/a.csv", files: map[string]string{"A.csv": "new"}},
		"another case": {from: "a.csv", files: map[string]string{"in/a.csv": "new", "A.csv": "old"}},
		"source gone":  {from: "x.csv", files: map[string]string{"in/a.csv": "new", "A.csv": "old"}, err: "not exist"},
		"rename refused": {from: "in/a.csv", fail: func(op, from, _ string) error {
			if op == "rename" && from == "in/a.csv" {
				return refused
			}
			return nil
		}, files: map[string]string{"in/a.csv": "new", "A.csv": "old"}, err: "refused"},
		"delete refused": {from: "in/a.csv", fail: func(op, _, _ string) error {
			if op == "remove" {
				return refused
			}
			return nil
		}, files: map[string]string{"in/a.csv": "new", "A.csv": "old"}, err: "refused"},
	} {
		f := &foldFS{files: map[string]string{"in/a.csv": "new", "a.csv": "old"}, fail: tt.fail}
		if f.fail == nil {
			f.fail = func(string, string, string) error { return nil }
		}
		err := replaceFile(f, f.rename, tt.from, "A.csv")
		if (err == nil) != (tt.err == "") || err != nil && !strings.Contains(err.Error(), tt.err) {
			t.Errorf("%s: %v, want %q", name, err, tt.err)
		}
		if !maps.Equal(f.files, tt.files) {
			t.Errorf("%s: files %v, want %v", name, f.files, tt.files)
		}
	}
}

// Two spellings of one key: S3 would delete the object after copying it onto itself.
func TestS3RenameSameKey(t *testing.T) {
	for _, to := range []string{"/in/a.csv", "in//a.csv"} {
		if err := (&s3FS{}).Rename("in/a.csv", to, true); err == nil || !strings.Contains(err.Error(), "are the same") {
			t.Errorf("%s: %v", to, err)
		}
	}
}
