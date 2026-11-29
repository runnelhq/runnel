package secretstore

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// tryLock takes the exclusive lock of the first byte of an open file without waiting;
// false if another holds it. LockFileEx belongs to the handle, so two handles in one
// process exclude each other as well.
func tryLock(fh *os.File) (bool, error) {
	var ol windows.Overlapped
	err := windows.LockFileEx(windows.Handle(fh.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &ol)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, windows.ERROR_LOCK_VIOLATION), errors.Is(err, windows.ERROR_IO_PENDING):
		return false, nil
	default:
		return false, &os.PathError{Op: "lock", Path: fh.Name(), Err: err}
	}
}

func unlockFile(fh *os.File) {
	var ol windows.Overlapped
	_ = windows.UnlockFileEx(windows.Handle(fh.Fd()), 0, 1, 0, &ol)
}

// busy reports errors of a file another process has open: Go opens files without
// FILE_SHARE_DELETE, so replacing a file fails while a reader has it open, and opening it
// can fail for a moment while it is replaced.
func busy(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}
