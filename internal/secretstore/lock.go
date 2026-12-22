package secretstore

import (
	"errors"
	"io/fs"
	"os"

	"github.com/runnelhq/runnel/internal/filelock"
)

// ErrBusy is returned when another process changes the store for longer than lockWait.
var ErrBusy = errors.New("the local secret store is in use by another process; try again")

// lockWait is how long a change waits for another process.
var lockWait = filelock.DefaultWait

// lock takes the exclusive lock of path, a file next to the one it guards.
func lock(path string) (unlock func(), err error) {
	unlock, err = filelock.Lock(path, lockWait)
	if errors.Is(err, filelock.ErrBusy) {
		return nil, ErrBusy
	}
	return unlock, err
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
	err = filelock.Retry(func() (err error) {
		data, err = os.ReadFile(path) //nolint:gosec // path in the store
		return err
	})
	if !errors.Is(err, fs.ErrNotExist) {
		return data, err
	}
	if data, err = create(); err != nil {
		return nil, err
	}
	if err := filelock.Replace(path, ".key-*.tmp", data); err != nil {
		return nil, err
	}
	return data, nil
}
