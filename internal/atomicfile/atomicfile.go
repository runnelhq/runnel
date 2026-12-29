// Package atomicfile writes the files of actions and transforms as a whole: into a
// temporary file next to the target, which takes its place once it is complete. A reader
// never sees half a file, and a failed run leaves the old one as it was.
package atomicfile

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/runnelhq/runnel/internal/filelock"
)

// File is the temporary file. Either Commit or Discard ends it; Discard after Commit does
// nothing, so that it can be deferred.
type File struct {
	*os.File
	// Modified becomes the modification time of the file; zero: when it was written.
	Modified time.Time

	target string
	ended  bool
}

// Create creates the temporary file for target in its folder, which must exist.
func Create(target string) (*File, error) {
	dir, base := filepath.Split(target)
	for try := 0; ; try++ {
		name := filepath.Join(dir, "."+base+"."+rand.Text()[:10]+".tmp")
		// Not os.CreateTemp: its files are readable by this user only, and stay so.
		f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o666) //nolint:gosec // like any new file of a program; the umask of the user applies
		if errors.Is(err, fs.ErrExist) && try < 100 {
			continue
		}
		if err != nil {
			return nil, err
		}
		return &File{File: f, target: target}, nil
	}
}

// Commit closes the file and puts it in the place of the target, with the permissions of
// the file it replaces. If that fails, the temporary file is removed.
func (f *File) Commit() error {
	if f.ended {
		return fs.ErrClosed
	}
	f.ended = true
	err := f.Close()
	if err == nil && runtime.GOOS != "windows" { // there, the folder decides about the permissions
		if info, serr := os.Stat(f.target); serr == nil && info.Mode().IsRegular() {
			err = os.Chmod(f.Name(), info.Mode().Perm())
		}
	}
	if err == nil && !f.Modified.IsZero() {
		_ = os.Chtimes(f.Name(), f.Modified, f.Modified) // some file systems do not keep it
	}
	if err == nil {
		// Under Windows, a virus scanner or a reader can hold the target for a moment.
		err = filelock.Retry(func() error { return os.Rename(f.Name(), f.target) })
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// CommitAs is Commit with another target in the same folder.
func (f *File) CommitAs(target string) error {
	f.target = target
	return f.Commit()
}

// Discard closes and removes the temporary file; the target stays as it was.
func (f *File) Discard() {
	if f.ended {
		return
	}
	f.ended = true
	_ = f.Close()
	_ = os.Remove(f.Name())
}

// Write replaces the file target with data.
func Write(target string, data []byte) error {
	f, err := Create(target)
	if err != nil {
		return err
	}
	defer f.Discard()
	if _, err := f.Write(data); err != nil {
		return err
	}
	return f.Commit()
}
