package file

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/runnelhq/runnel/internal/fileops"
)

// localFS is the local file system for the shared core of the file actions (Q-FileFS,
// #511): paths of the operating system as paths.Resolve returns them (drives, UNC paths),
// links followed where the core asks for it, the reasons of errors from package os.
type localFS struct{}

func (localFS) Stat(p string) (fs.FileInfo, error)  { return os.Stat(p) }
func (localFS) Lstat(p string) (fs.FileInfo, error) { return os.Lstat(p) }
func (localFS) MkdirAll(dir string) error           { return os.MkdirAll(dir, 0o755) }
func (localFS) Remove(p string) error               { return os.Remove(p) }
func (localFS) RemoveDir(p string) error            { return os.Remove(p) }

// Rename replaces an existing file on all systems (os.Rename). A failure other than a
// missing source or a refused access is taken as another drive or share (otherVolume).
func (localFS) Rename(from, to string, _ bool) error {
	err := os.Rename(from, to)
	if err == nil || errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
		return err
	}
	return otherVolume{err}
}

// ReadDir returns the entries of a folder; one removed in the meantime is left out.
func (localFS) ReadDir(dir string) ([]fs.FileInfo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]fs.FileInfo, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	return out, nil
}

// local returns the local file system for the core: names ignore case on Windows, as in
// Explorer; no limit of entries; messages name the path without a suffix.
func local() *fileops.Tree {
	return &fileops.Tree{
		FS:    localFS{},
		Caps:  fileops.Caps{FoldCase: runtime.GOOS == "windows", OSPaths: true},
		Plain: plain,
	}
}

// SameFile reports whether two existing paths are the same file, e.g. through a link or
// in another case on Windows.
func (localFS) SameFile(a, b string) bool {
	ia, err1 := os.Stat(a)
	ib, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(ia, ib)
}

// otherVolume is the error of a rename across drives or shares; file.move then copies
// and deletes the source. It does not unwrap, so that plain keeps it.
type otherVolume struct{ err error }

func (o otherVolume) Error() string { return o.err.Error() }

// find returns the existing files and folders a path stands for, sorted: the path itself
// if it exists (as what a link points to), or the entries of its folder whose names match
// the wildcards of its last element, also broken links. Info is what a link points to
// where it can be read. A missing path or folder gives nothing and no error.
func find(tree *fileops.Tree, p string) ([]fileops.Entry, error) {
	if !hasWildcard(p) {
		return tree.Find(p, true, 0)
	}
	found, err := tree.Find(p, false, 0)
	for i, e := range found {
		if e.Info.Mode()&fs.ModeSymlink != 0 {
			if info, err := os.Stat(e.Path); err == nil {
				found[i].Info = info
			}
		}
	}
	return found, err
}

// Dest is a local file written via a temporary file in its folder, renamed when complete,
// so that no half file remains (file.copy, transfer.download).
type Dest struct {
	Path     string
	IfExists string    // replace, skip (Write returns fileops.ErrSkipped) or fail
	Verb     string    // e.g. copy or download, for the messages
	Source   string    // what is written, for the messages
	Modified time.Time // modification time of the file; zero: now
}

// Write writes the file with what fill writes; the errors of fill are returned as they are.
func (d Dest) Write(fill func(w io.Writer) error) (err error) {
	if t, err := os.Stat(d.Path); err == nil {
		switch {
		case t.IsDir():
			return fmt.Errorf("cannot %s %q to %q: a folder with this name exists", d.Verb, d.Source, d.Path)
		case d.IfExists == "skip":
			return fileops.ErrSkipped
		case d.IfExists != "replace":
			return fmt.Errorf("cannot %s %q: %q already exists (set ifExists: replace or skip)", d.Verb, d.Source, d.Path)
		}
	}
	dir := filepath.Dir(d.Path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("cannot create folder %q: %w", dir, plain(err))
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(d.Path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("cannot write to %q: %w", dir, plain(err))
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if err = fill(tmp); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("cannot write %q: %w", d.Path, plain(err))
	}
	if !d.Modified.IsZero() {
		_ = os.Chtimes(tmp.Name(), d.Modified, d.Modified)
	}
	if err = os.Rename(tmp.Name(), d.Path); err != nil {
		return fmt.Errorf("cannot write %q: %w", d.Path, plain(err))
	}
	return nil
}
