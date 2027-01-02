package paths

import (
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
