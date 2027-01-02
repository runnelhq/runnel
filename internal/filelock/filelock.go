// Package filelock changes small files that several processes share (console, editor,
// service), e.g. the local secret store and the approvals of plugins: an exclusive lock
// next to the file, and replacing the file as a whole so that readers need no lock.
package filelock

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

// ErrBusy is returned by Lock when another process holds the lock for too long.
var ErrBusy = errors.New("the file is in use by another process; try again")

// DefaultWait is how long callers usually wait for another process; changes take
// milliseconds.
const DefaultWait = 10 * time.Second

// The lock is tried again every poll; a busy file on Windows (a reader has it open) up to
// busyWait.
const (
	poll     = 20 * time.Millisecond
	busyWait = time.Second
)

// Lock takes the exclusive lock of path (a lock file next to the file it guards; it is
// created and stays), so that only one process at a time reads, changes and writes that
// file. It waits up to wait for another holder. The lock belongs to the open file, so it
// ends with the process as well; unlock releases it.
func Lock(path string, wait time.Duration) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	fh, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // path of the caller, not from a request
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		ok, err := tryLock(fh)
		if ok {
			return func() {
				unlockFile(fh)
				_ = fh.Close()
			}, nil
		}
		if err == nil && time.Now().After(deadline) {
			err = ErrBusy
		}
		if err != nil {
			_ = fh.Close()
			return nil, err
		}
		time.Sleep(poll)
	}
}

// Retry calls fn again while it fails with a busy file (Windows: a sharing violation while
// another process has the file open), up to a second.
func Retry(fn func() error) error { return RetryFor(busyWait, fn) }

// RetryFor is Retry with another limit, e.g. for a program a virus scanner looks at.
func RetryFor(wait time.Duration, fn func() error) error {
	deadline := time.Now().Add(wait)
	for {
		err := fn()
		if err == nil || !busy(err) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(poll)
	}
}

// Replace writes data to path via a temporary file (pattern as for os.CreateTemp) and a
// rename, so that a reader sees the old or the new content, never half of it.
func Replace(path, pattern string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), pattern)
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = Retry(func() error { return os.Rename(tmp.Name(), path) })
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}
