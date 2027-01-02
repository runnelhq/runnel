package update

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/filelock"
)

const (
	// busyWait is how long a change of a program tries again while a virus scanner or
	// another program has the file open (Windows).
	busyWait = 15 * time.Second
	// startTimeout is how long a program may take to name its version; a virus scanner can
	// look at a new one before it starts.
	startTimeout = time.Minute
)

// Kept returns where the previous program stays for the way back: runnel-old.exe next to
// runnel.exe.
func Kept(program string) string {
	ext := programExt(program)
	return strings.TrimSuffix(program, ext) + "-old" + ext
}

// programExt returns .exe of a program for Windows, else nothing: runnel-1.3 has no ending.
func programExt(program string) string {
	if ext := filepath.Ext(program); strings.EqualFold(ext, ".exe") {
		return ext
	}
	return ""
}

// Installed returns the program a kept one belongs to, or false if program is no kept one.
func Installed(program string) (string, bool) {
	ext := programExt(program)
	base := strings.TrimSuffix(program, ext)
	if len(base) < 4 || !strings.EqualFold(base[len(base)-4:], "-old") {
		return "", false
	}
	return base[:len(base)-4] + ext, true
}

// CheckFolder reports an error if files next to the program cannot be changed.
func CheckFolder(program string) error {
	f, err := newProgramFile(program)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return fmt.Errorf("no permission to change files in %s: %w", filepath.Dir(program), err)
		}
		return err
	}
	_ = f.Close()
	return remove(f.Name())
}

// CheckKept reports an error if the program of an earlier update is still running, so that
// Install cannot replace it. Only Windows keeps the file of a running program.
func CheckKept(program string) error {
	if runtime.GOOS != "windows" {
		return nil
	}
	kept := Kept(program)
	err := filelock.Retry(func() error {
		f, err := os.OpenFile(kept, os.O_RDWR, 0)
		if err != nil {
			return err
		}
		return f.Close()
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s from an earlier update cannot be replaced; is it still running? %w", filepath.Base(kept), err)
	}
	return nil
}

// newProgramFile creates an empty file next to the program, with an ending Windows starts.
func newProgramFile(program string) (*os.File, error) {
	return os.CreateTemp(filepath.Dir(program), "runnel-new-*"+programExt(program))
}

func remove(path string) error {
	return filelock.RetryFor(busyWait, func() error { return os.Remove(path) })
}

// Staged is a new program next to the one it replaces. It lies there, not in the folder
// for temporary files: only who could change the installed program can change it between
// its check and its start.
type Staged struct {
	path, program string
}

// Stage writes the program of the archive next to the installed program.
func (a *Archive) Stage(program string) (*Staged, error) {
	f, err := newProgramFile(program)
	if err != nil {
		return nil, err
	}
	s := &Staged{path: f.Name(), program: program}
	_, err = f.Write(a.program)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && runtime.GOOS != "windows" { // there, the folder decides about the permissions
		var info os.FileInfo
		if info, err = os.Stat(program); err == nil {
			err = os.Chmod(s.path, info.Mode().Perm())
		}
	}
	if err != nil {
		s.Discard()
		return nil, err
	}
	return s, nil
}

// Path returns where the new program lies until Install.
func (s *Staged) Path() string { return s.path }

// Discard removes the new program; after Install it does nothing.
func (s *Staged) Discard() {
	if s.path != "" {
		_ = remove(s.path)
		s.path = ""
	}
}

// Install renames the installed program to Kept, which Windows allows while it runs, and
// puts the new one in its place. If that fails, the installed program is back.
func (s *Staged) Install() error {
	kept := Kept(s.program)
	if err := rename(s.program, kept); err != nil {
		return err
	}
	if err := rename(s.path, s.program); err != nil {
		return back(err, kept, s.program)
	}
	s.path = ""
	return nil
}

// Exchange swaps the installed program and the kept one. If that fails, both are as before.
func Exchange(program string) error {
	kept := Kept(program)
	f, err := newProgramFile(program) // a free name
	if err != nil {
		return err
	}
	_ = f.Close()
	free := f.Name()
	if err := rename(program, free); err != nil {
		_ = remove(free)
		return err
	}
	if err := rename(kept, program); err != nil {
		return back(err, free, program)
	}
	if err := rename(free, kept); err != nil {
		if berr := rename(program, kept); berr != nil {
			return fmt.Errorf("%w; the previous version is installed, the other one is %s", err, free)
		}
		return back(err, free, program)
	}
	return nil
}

// Undo returns to the program before Install and removes the new one.
func Undo(program string) error {
	if err := Exchange(program); err != nil {
		return err
	}
	_ = remove(Kept(program)) // if it stays, the next update replaces it
	return nil
}

// back renames from to program after err; the installed program has its name again then.
func back(err error, from, program string) error {
	if berr := rename(from, program); berr != nil {
		return fmt.Errorf("%w; the installed program is now %s, rename it to %s: %w", err, from, filepath.Base(program), berr)
	}
	return err
}

func rename(from, to string) error {
	return filelock.RetryFor(busyWait, func() error { return os.Rename(from, to) })
}

// ProgramVersion starts a program and returns the version it names.
func ProgramVersion(ctx context.Context, program string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, program, "version", "--short").Output()
	if err != nil {
		return "", fmt.Errorf("%s does not start: %w", filepath.Base(program), err)
	}
	return strings.TrimSpace(string(out)), nil
}
