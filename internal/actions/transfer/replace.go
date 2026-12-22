package transfer

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// replacer is what a server without a replacing rename offers.
type replacer interface {
	Stat(p string) (fs.FileInfo, error)
	Remove(p string) error
}

// replaceFile renames from to the existing file to on a server whose rename does not
// replace. The existing file is set aside under a temporary name first and removed at the
// end, never before: when the rename fails, or when both paths turn out to be the same
// file (a link, or another case on a server that ignores it), it goes back to its place.
func replaceFile(f replacer, rename func(from, to string) error, from, to string) error {
	aside := path.Join(path.Dir(to), tempName(path.Base(to)))
	if err := rename(to, aside); err != nil {
		if _, serr := f.Stat(to); errors.Is(serr, fs.ErrNotExist) {
			return rename(from, to) // removed by someone else meanwhile
		}
		return err
	}
	back := func(cause error) error {
		if err := rename(aside, to); err != nil {
			return fmt.Errorf("%v; the file it was to replace is now %q", plain(cause), aside) //nolint:errorlint // plain hides the text of a wrapped error
		}
		return cause
	}
	err := rename(from, to)
	if err == nil {
		if err = f.Remove(aside); err == nil {
			return nil
		}
		// The existing file may not be deleted: nothing changes.
		if uerr := rename(to, from); uerr != nil {
			return fmt.Errorf("%v; the replaced file is still there as %q", plain(err), aside) //nolint:errorlint // as above
		}
		return back(err)
	}
	_, gone := f.Stat(from)
	if rerr := back(err); rerr != err { //nolint:errorlint // the same error: the file is back
		return rerr
	}
	if _, serr := f.Stat(from); errors.Is(gone, fs.ErrNotExist) && serr == nil {
		if strings.EqualFold(path.Clean(from), path.Clean(to)) {
			return nil // another case of the same name: the file has it now
		}
		return fmt.Errorf("%q and %q are the same file", from, to)
	}
	return err
}
