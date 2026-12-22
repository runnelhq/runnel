// Package logfile writes a log file that is rotated by size (roadmap S41): when the
// file would grow beyond its limit, it is renamed to <name>.1, older ones move on to
// <name>.2 … up to the number of old files kept (S71), and a new file is started. The
// Windows service writes its server log with it; NewHandler formats its lines.
package logfile

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// DefaultMaxSize is the size from which a log file is rotated; DefaultKeep is the number
// of old files kept.
const (
	DefaultMaxSize = 10 << 20
	DefaultKeep    = 5
)

// retryRotate is the pause after a rotation that failed, e.g. because a program on Windows
// has the file open: until then the lines go to the full file.
const retryRotate = time.Minute

// File is a log file; it is safe for use by several goroutines.
type File struct {
	path string
	max  int64
	keep int

	mu     sync.Mutex
	f      *os.File // nil while the file cannot be opened
	size   int64
	closed bool
	retry  time.Time // earliest next rotation after a failed one
}

// Open opens the log file at path for appending, creating it and its folder if
// needed. limit is the size from which it is rotated (DefaultMaxSize if 0), keep the
// number of old files kept (DefaultKeep if 0).
func Open(path string, limit int64, keep int) (*File, error) {
	if limit <= 0 {
		limit = DefaultMaxSize
	}
	if keep <= 0 {
		keep = DefaultKeep
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("cannot create the log folder: %w", err)
	}
	l := &File{path: path, max: limit, keep: keep}
	if err := l.open(); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *File) open() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("cannot open the log file: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("cannot open the log file: %w", err)
	}
	l.f, l.size = f, info.Size()
	return nil
}

// Write appends p, rotating the file first if p would make it larger than the limit.
// A single write is never split. A file that cannot be rotated goes on growing rather than
// losing messages.
func (l *File) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return 0, os.ErrClosed
	}
	if l.f != nil && l.size > 0 && l.size+int64(len(p)) > l.max && !time.Now().Before(l.retry) {
		_ = l.f.Close()
		l.f = nil
		if !l.rotate() {
			l.retry = time.Now().Add(retryRotate)
		}
	}
	if l.f == nil {
		if err := l.open(); err != nil {
			return 0, err
		}
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}

// rotate moves the old files on (<path>.1 to .2 …, the oldest is replaced) and renames the
// closed file to <path>.1; Windows cannot rename an open file. It reports whether that
// worked. The file moves out of the way first, so that nothing changes when it is in use;
// old files move only up to the first free number, so that trying again after a failure
// in between drops none.
func (l *File) rotate() bool {
	next := l.path + ".next"
	if os.Rename(l.path, next) != nil {
		return false
	}
	old := func(i int) string { return fmt.Sprintf("%s.%d", l.path, i) }
	last := 1
	for last < l.keep {
		if _, err := os.Lstat(old(last)); err != nil {
			break
		}
		last++
	}
	for i := last - 1; i >= 1; i-- {
		if os.Rename(old(i), old(i+1)) != nil {
			_ = os.Rename(next, l.path)
			return false
		}
	}
	if os.Rename(next, old(1)) != nil {
		_ = os.Rename(next, l.path)
		return false
	}
	return true
}

// Close closes the file.
func (l *File) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}
