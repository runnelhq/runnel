package secretstore

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// ErrBusy is returned when another process changes the store for longer than lockWait.
var ErrBusy = errors.New("the local secret store is in use by another process; try again")

// Waiting for another process: changes take milliseconds, so the lock is tried again every
// lockPoll up to lockWait; a busy file on Windows (a reader has it open) up to busyWait.
var (
	lockWait = 10 * time.Second
	busyWait = time.Second
)

const lockPoll = 20 * time.Millisecond

// lock takes the exclusive lock of path (a lock file next to the file it guards; it is
// created and stays), so that only one process at a time reads, changes and writes that
// file. The lock belongs to the open file, so it ends with the process as well; unlock
// releases it.
func lock(path string) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil { //nolint:gosec // folder of the store
		return nil, err
	}
	fh, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // path in the store, not from a request
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(lockWait)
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
		time.Sleep(lockPoll)
	}
}

// retry calls fn again while it fails with a busy file (Windows: a sharing violation while
// another process has the file open), up to busyWait.
func retry(fn func() error) error {
	deadline := time.Now().Add(busyWait)
	for {
		err := fn()
		if err == nil || !busy(err) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(lockPoll)
	}
}

// createOnce returns the content of path. If the file does not exist, it stores the
// result of create under the lock of the file; a process that waited for the lock finds
// the file and returns its content, so that concurrent processes all end with the same
// content (one key of the store, never two).
func createOnce(path string, create func() ([]byte, error)) ([]byte, error) {
	unlock, err := lock(path + ".lock")
	if err != nil {
		return nil, err
	}
	defer unlock()
	var data []byte
	err = retry(func() (err error) {
		data, err = os.ReadFile(path) //nolint:gosec // path in the store
		return err
	})
	if !errors.Is(err, fs.ErrNotExist) {
		return data, err
	}
	if data, err = create(); err != nil {
		return nil, err
	}
	if err := replace(path, ".key-*.tmp", data); err != nil {
		return nil, err
	}
	return data, nil
}

// replace writes data to path via a temporary file and a rename, so that a reader sees the
// old or the new content, never half of it.
func replace(path, pattern string, data []byte) error {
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
		err = retry(func() error { return os.Rename(tmp.Name(), path) }) //nolint:gosec // paths in the store
	}
	if err != nil {
		_ = os.Remove(tmp.Name()) //nolint:gosec // temporary file in the store
	}
	return err
}
