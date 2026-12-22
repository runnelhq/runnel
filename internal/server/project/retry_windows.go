package project

import (
	"errors"
	"time"

	"golang.org/x/sys/windows"
)

// retryFor is how long a change tries again while another reader holds the file.
const retryFor = 2 * time.Second

// retry runs fn, which renames or deletes a file. Under Windows, that fails with "access
// denied" or a sharing violation while another part of the server reads the file
// (os.ReadFile opens files without allowing them to be replaced or deleted); the read ends
// after a few milliseconds, so retry tries again for a short time, as the go command does
// in cmd/go/internal/robustio.
func retry(fn func() error) error {
	deadline := time.Now().Add(retryFor)
	wait := time.Millisecond
	for {
		err := fn()
		if err == nil || !transient(err) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(wait)
		wait = min(2*wait, 100*time.Millisecond)
	}
}

func transient(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION)
}
