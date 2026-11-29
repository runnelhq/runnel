//go:build !windows

package secretstore

import (
	"errors"
	"os"
	"syscall"
)

// tryLock takes the exclusive lock of an open file without waiting; false if another
// holds it. flock belongs to the open file, so two opens in one process exclude each
// other as well.
func tryLock(fh *os.File) (bool, error) {
	for {
		err := syscall.Flock(int(fh.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) //nolint:gosec // a file descriptor fits in int
		switch {
		case err == nil:
			return true, nil
		case errors.Is(err, syscall.EINTR):
			continue
		case errors.Is(err, syscall.EWOULDBLOCK):
			return false, nil
		default:
			return false, &os.PathError{Op: "lock", Path: fh.Name(), Err: err}
		}
	}
}

func unlockFile(fh *os.File) {
	_ = syscall.Flock(int(fh.Fd()), syscall.LOCK_UN) //nolint:gosec // a file descriptor fits in int
}

// busy reports errors of a file another process has open; only Windows has them.
func busy(error) bool { return false }
