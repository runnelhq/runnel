package transfer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/filelock"
	"github.com/runnelhq/runnel/internal/paths"
)

var (
	// errOutside marks a path that leaves the folder of a local connection.
	errOutside = errors.New("the path leads out of the folder of the connection (.. or a link; a link inside needs a relative target)")
	// errNotCreated is a missing folder that a run creates.
	errNotCreated = errors.New("the folder does not exist yet")
)

// localFS is the folder of a local connection (S155), used like a server. All access goes
// through os.Root, so that neither .. nor a link leads out of the folder.
type localFS struct {
	root   *os.Root
	dir    string // the folder as a path of the operating system
	closed atomic.Bool
}

// localPath turns a POSIX path of the actions into a path below the folder, which is "."
// ("/" is the same). Unlike a server, it refuses a path that leaves the folder instead of
// ending at its top.
func localPath(p string) (string, error) {
	p = path.Clean(strings.TrimLeft(p, "/"))
	if p == ".." || strings.HasPrefix(p, "../") {
		return "", errOutside
	}
	if runtime.GOOS == "windows" && p != "." {
		for name := range strings.SplitSeq(p, "/") {
			if !localName(name) {
				return "", fmt.Errorf("%q is not allowed as a file name on Windows", name)
			}
		}
	}
	return filepath.FromSlash(p), nil
}

// localError returns the reason of an error without the operation and the local path.
func localError(err error) error {
	if le, ok := errors.AsType[*os.LinkError](err); ok {
		err = le.Err
	}
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		err = pe.Err
	}
	// Package os does not export this error; TestLocalPaths notices another text.
	if err != nil && err.Error() == "path escapes from parent" {
		return errOutside
	}
	return err
}

// at calls fn with the path below the folder.
func (f *localFS) at(p string, fn func(name string) error) error {
	name, err := localPath(p)
	if err != nil {
		return err
	}
	return localError(fn(name))
}

func (f *localFS) Stat(p string) (info fs.FileInfo, err error) {
	err = f.at(p, func(name string) error { info, err = f.root.Stat(name); return err })
	return info, err
}

func (f *localFS) Lstat(p string) (info fs.FileInfo, err error) {
	err = f.at(p, func(name string) error { info, err = f.root.Lstat(name); return err })
	return info, err
}

// ReadDir returns the entries of a folder; one removed in the meantime is left out.
func (f *localFS) ReadDir(dir string) (out []fs.FileInfo, err error) {
	err = f.at(dir, func(name string) error {
		d, err := f.root.Open(name)
		if err != nil {
			return err
		}
		names, err := d.Readdirnames(-1)
		_ = d.Close()
		if err != nil {
			return err
		}
		for _, n := range names {
			info, err := f.root.Lstat(filepath.Join(name, n))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			out = append(out, info)
		}
		return nil
	})
	return out, err
}

func (f *localFS) MkdirAll(dir string) error {
	return f.at(dir, func(name string) error { return f.root.MkdirAll(name, 0o755) })
}

func (f *localFS) Chtimes(p string, t time.Time) {
	_ = f.at(p, func(name string) error { return f.root.Chtimes(name, t, t) })
}

func (f *localFS) Remove(p string) error    { return f.at(p, f.root.Remove) }
func (f *localFS) RemoveDir(p string) error { return f.at(p, f.root.Remove) }
func (f *localFS) Getwd() (string, error)   { return "/", nil }

// Lost reports that the folder is gone, e.g. a share that does not answer.
func (f *localFS) Lost(error) bool {
	_, err := os.Stat(f.dir)
	return err != nil
}

// Create writes a new file; an existing one is an error.
func (f *localFS) Create(p string, r io.Reader) error {
	return f.at(p, func(name string) error {
		out, err := f.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, openReader{f, r}); err != nil {
			_ = out.Close()
			return err
		}
		return out.Close()
	})
}

// Retrieve reads a file into w.
func (f *localFS) Retrieve(p string, w io.Writer) error {
	return f.at(p, func(name string) error {
		in, err := f.root.Open(name)
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }()
		_, err = io.Copy(w, openReader{f, in})
		return err
	})
}

// Rename renames in the folder and replaces an existing file in one step. Without replace
// an existing target is an error. Under Windows, a virus scanner or a reader can hold a
// file for a moment.
func (f *localFS) Rename(from, to string, replace bool) error {
	return f.at(from, func(old string) error {
		return f.at(to, func(name string) error {
			if !replace {
				if _, err := f.root.Lstat(name); err == nil {
					return fs.ErrExist
				} else if !errors.Is(err, fs.ErrNotExist) {
					return err
				}
			}
			return filelock.Retry(func() error { return f.root.Rename(old, name) })
		})
	})
}

// SameFile reports whether two existing paths are the same file, e.g. through a link or in
// another case on Windows.
func (f *localFS) SameFile(a, b string) bool {
	ia, err1 := f.Stat(a)
	ib, err2 := f.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(ia, ib)
}

// Close ends the access to the folder and a transfer that is running.
func (f *localFS) Close() {
	f.closed.Store(true)
	_ = f.root.Close()
}

// openReader reads until the connection is closed (timeout, cancelled run): closing the
// folder does not end the transfer of an open file.
type openReader struct {
	f *localFS
	r io.Reader
}

func (o openReader) Read(p []byte) (int, error) {
	if o.f.closed.Load() {
		return 0, fs.ErrClosed
	}
	return o.r.Read(p)
}

func dialLocalConn(ctx context.Context, c connection.Resolved) (*session, error) {
	return dialLocal(ctx, c, true)
}

// dialLocal opens the folder of the connection; create creates a missing one inside the
// project folder, otherwise that is errNotCreated.
func dialLocal(ctx context.Context, c connection.Resolved, create bool) (*session, error) {
	var cfg connections.Local
	if err := connections.Builtin().Decode(c, &cfg); err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.Path) == "" {
		return nil, errors.New("path is empty")
	}
	dir := paths.Resolve(ctx, cfg.Path)
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		if err = createFolder(paths.Base(ctx), dir, create); err != nil {
			if errors.Is(err, errOutside) {
				return nil, fmt.Errorf("the folder %q does not exist; Runnel creates it only inside the project folder", cfg.Path)
			}
			return nil, err
		}
		root, err = os.OpenRoot(dir)
	}
	if err != nil {
		return nil, fmt.Errorf("cannot open the folder %q: %w", cfg.Path, plain(localError(err)))
	}
	return &session{addr: "local folder " + cfg.Path, fs: &localFS{root: root, dir: dir}}, nil
}

// createFolder creates dir if it lies inside the project folder, also after links;
// otherwise it returns errOutside. Git keeps no empty folders, so a fresh clone lacks it;
// a missing folder outside is rather a drive that is not connected.
func createFolder(project, dir string, create bool) error {
	if project == "" {
		return errOutside
	}
	rel, err := filepath.Rel(project, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return errOutside
	}
	root, err := os.OpenRoot(project)
	if err != nil {
		return fmt.Errorf("cannot open the project folder: %w", localError(err))
	}
	defer func() { _ = root.Close() }()
	if !create {
		// The part of the path that exists must not leave the project either.
		for p := filepath.Dir(rel); ; p = filepath.Dir(p) {
			_, err := root.Stat(p)
			if err == nil {
				return errNotCreated
			}
			if !errors.Is(err, fs.ErrNotExist) {
				return localError(err)
			}
		}
	}
	if err := localError(root.MkdirAll(rel, 0o755)); err != nil {
		if errors.Is(err, errOutside) {
			return err
		}
		return fmt.Errorf("cannot create the folder %q: %w", rel, plain(err))
	}
	return nil
}

// checkLocal tests a local connection: the folder can be listed. Nothing is written.
func checkLocal(ctx context.Context, c connection.Resolved) (string, error) {
	s, err := dialLocal(ctx, c, false)
	if errors.Is(err, errNotCreated) {
		return fmt.Sprintf("the folder %v does not exist yet; a run creates it", c.With["path"]), nil
	}
	if err != nil {
		return "", fmt.Errorf("connection %s: %w", c.Name, err)
	}
	defer s.close()
	entries, err := s.fs.ReadDir("/")
	if err != nil {
		return "", fmt.Errorf("connection %s: cannot read the %s: %w", c.Name, s.addr, plain(err))
	}
	return fmt.Sprintf("the folder %v can be read; it has %s", c.With["path"], countEntries(len(entries))), nil
}

// inside reports whether the path p of this computer, which need not exist, is the folder
// info or lies in it, whatever links or upper and lower case the paths use.
func inside(p string, folder fs.FileInfo) bool {
	p, err := filepath.Abs(p)
	if err != nil {
		return false
	}
	for ; ; p = filepath.Dir(p) {
		if target, err := filepath.EvalSymlinks(p); err == nil {
			p = target
			break
		}
		if p == filepath.Dir(p) {
			return false
		}
	}
	for {
		if info, err := os.Stat(p); err == nil && os.SameFile(info, folder) {
			return true
		}
		up := filepath.Dir(p)
		if up == p {
			return false
		}
		p = up
	}
}

// intoItself refuses a transfer between the folder source and target when target lies in
// it: with a local connection both sides are folders of this computer, and the walk would
// find its own copies without end. from and to are the paths on this computer.
func intoItself(verb, source, target, from, to string) error {
	info, err := os.Stat(from)
	if err != nil || !info.IsDir() || !inside(to, info) {
		return nil //nolint:nilerr // a missing source is reported by the transfer itself
	}
	return fmt.Errorf("cannot %s %q into itself (%q)", verb, source, target)
}

// local returns the path on this computer of a path on the server; ok is false unless the
// connection is a local folder.
func (s *session) local(p string) (string, bool) {
	f, ok := s.fs.(*localFS)
	if !ok {
		return "", false
	}
	name, err := localPath(p)
	return filepath.Join(f.dir, name), err == nil
}
