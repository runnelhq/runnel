package check

import (
	"path/filepath"
	"runtime"
	"strings"

	"github.com/runnelhq/runnel/internal/model"
)

// Blocks returns the building blocks the names in a file refer to (ADR 0032): those of
// the project, or without a project those in the folder of the file (the folder relative
// paths refer to then, ADR 0020). nil if there is neither a project nor a file, or the
// folder cannot be walked (that is reported with the project).
func Blocks(projectDir, file string) *model.Blocks {
	dir := projectDir
	if dir == "" {
		if file == "" {
			return nil
		}
		dir = filepath.Dir(file)
	}
	b, err := model.ScanProject(dir)
	if err != nil {
		return nil
	}
	return b
}

// Absolute returns an absolute, cleaned path for comparisons (case-insensitive on Windows).
func Absolute(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if runtime.GOOS == "windows" {
		return strings.ToLower(filepath.Clean(path))
	}
	return filepath.Clean(path)
}
