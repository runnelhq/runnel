package file

import (
	"errors"
	"io/fs"
	"os"
	"runtime"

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

// Rename replaces an existing file on all systems (os.Rename).
func (localFS) Rename(from, to string, _ bool) error { return os.Rename(from, to) }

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
