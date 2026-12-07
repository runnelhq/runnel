package project

import (
	"errors"
	"time"

	"golang.org/x/sys/windows"
)

// renameRetry is how long rename tries again while another reader holds the target.
const renameRetry = 2 * time.Second

// rename replaces newname with oldname. Under Windows, replacing fails with "access denied"
// or a sharing violation while another part of the server reads the target (os.ReadFile
// opens files without allowing them to be replaced); the read ends after a few milliseconds,
// so rename tries again for a short time, as the go command does in cmd/go/internal/robustio.
func (f *Folder) rename(oldname, newname string) error {
	deadline := time.Now().Add(renameRetry)
	wait := time.Millisecond
	for {
		err := f.Root.Rename(oldname, newname)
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
