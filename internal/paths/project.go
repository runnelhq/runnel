package paths

import (
	"io/fs"
	"path/filepath"
	"runtime"
	"strings"
)

// ProjectKey returns the key of a project folder in the data folder (run history, secret
// store, approvals of plugins): its absolute, cleaned path, on Windows in lower case. The
// names of files are made from it; a change would lose what is stored.
func ProjectKey(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	return foldCase(abs), err
}

// SameProject reports whether two absolute paths are the same project folder, as
// ProjectKey compares them.
func SameProject(a, b string) bool { return foldCase(a) == foldCase(b) }

func foldCase(abs string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(abs) // C:\Data and c:\data are the same folder
	}
	return abs
}

// WalkProject walks the project folder fsys (an os.Root, so that no link swapped in while
// reading leads out of it) like fs.WalkDir, without hidden files and folders and without
// symbolic links. fn decides about limits and about folders that cannot be read.
func WalkProject(fsys fs.FS, fn fs.WalkDirFunc) error {
	return fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && p != "." && (strings.HasPrefix(d.Name(), ".") || d.Type()&fs.ModeSymlink != 0) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		return fn(p, d, err)
	})
}
