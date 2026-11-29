package check

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
)

// Resolve returns the file a path in core.run-workflow refers to, and its name for
// messages: relative to the project folder, or without a project to the folder of
// the calling workflow file.
func Resolve(projectDir, callerFile, path string) (file, name string) {
	if filepath.IsAbs(path) || filepath.VolumeName(path) != "" {
		return path, filepath.ToSlash(path)
	}
	if projectDir != "" {
		return filepath.Join(projectDir, path), filepath.ToSlash(filepath.Clean(path))
	}
	file = filepath.Join(filepath.Dir(callerFile), path)
	return file, filepath.ToSlash(file)
}

// InProject checks that a called file lies in the project folder (ADR 0008, Nachtrag
// S25b): calls cannot reach other files, also not with .. or an absolute path, so that
// a target built from values of a caller (e.g. parameters of an http trigger) stays in
// the project. Without a project folder every path is allowed. what is "workflow" or
// "pipeline", name the path for messages.
func InProject(projectDir, file, what, name string) error {
	if projectDir == "" {
		return nil
	}
	rel, err := filepath.Rel(Absolute(projectDir), Absolute(file))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("%s file %s lies outside the project folder; only files of the project can be called", what, name)
	}
	return nil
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
