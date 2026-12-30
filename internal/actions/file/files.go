// Package file contains the file actions of the namespace "file" (roadmap S09):
// file.exists, file.wait, file.copy, file.move, file.delete, file.mkdir and file.list.
//
// Paths may contain wildcards (*, ?, [abc]) in their last element, e.g. C:\in\*.csv;
// on Windows they match regardless of upper and lower case, like in Explorer. Relative
// paths refer to the project folder (ADR 0020, package paths). Each action lives in a file of its
// own (<name>.go) with its tests next to it; Register lists all of them (ADR 0013).
// The actions find, list, create, copy, move and delete through the shared core of the
// file actions (internal/fileops) over the local file system (local.go); Dest writes a
// local file via a temporary file (also for transfer.download).
package file

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/fileops"
	"github.com/runnelhq/runnel/internal/paths"
)

// HasWildcard reports whether the last element of a local path contains wildcards (also
// for transfer.upload).
func HasWildcard(path string) bool { return hasWildcard(path) }

// hasWildcard reports whether the last element of a path contains wildcards.
func hasWildcard(path string) bool {
	return strings.ContainsAny(filepath.Base(path), "*?[")
}

// match returns the existing files and folders a path stands for (find).
func match(path string) ([]string, error) {
	found, err := find(local(), path)
	out := make([]string, len(found))
	for i, e := range found {
		out[i] = e.Path
	}
	return out, err
}

// Match is match for other namespaces (archive.create): the files and folders a path
// with or without wildcards stands for, sorted; nothing found is no error.
func Match(path string) ([]string, error) { return match(path) }

// NameMatches is nameMatches for other namespaces (archive.extract).
func NameMatches(pattern, name string) bool { return nameMatches(pattern, name) }

// nameMatches matches a file name against wildcards; on Windows regardless of case.
func nameMatches(pattern, name string) bool { return local().MatchName(pattern, name) }

// plain returns the reason of a file system error without the operation and path,
// which the messages of the actions name themselves.
func plain(err error) error {
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		return pe.Err
	}
	if le, ok := errors.AsType[*os.LinkError](err); ok {
		return le.Err
	}
	return err
}

// list converts paths into a list for result.output.
func list(paths []string) []any {
	out := make([]any, len(paths))
	for i, p := range paths {
		out[i] = p
	}
	return out
}

// IsFolder reports whether a local path is an existing folder (also for transfer.*).
func IsFolder(path string) bool { return isFolder(path) }

// isFolder reports whether a path is an existing folder.
func isFolder(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// EndsWithSeparator reports whether a local path ends with \ or /, i.e. names a folder
// (also for transfer.download).
func EndsWithSeparator(path string) bool { return endsWithSeparator(path) }

// endsWithSeparator reports whether a path ends with \ or /, i.e. names a folder.
func endsWithSeparator(path string) bool {
	return strings.HasSuffix(path, "/") || strings.HasSuffix(path, string(filepath.Separator))
}

// transfer copies or moves files and folders (file.copy, file.move).
type transfer struct {
	Source   string `json:"source" doc:"File or folder, relative to the project folder or absolute; wildcards are allowed in the name, e.g. *.csv" schema:"required,example=C:\\in\\*.csv,path"`
	Target   string `json:"target" doc:"Target folder, relative to the project folder or absolute; for a single file also a new file name. A growing archive belongs outside the project folder: an absolute or UNC path, best in a variable per environment, e.g. ${ARCHIVE}/orders" schema:"required,example=D:\\archive,path"`
	IfExists string `json:"ifExists" doc:"If a file exists in the target: replace it, skip it (it stays and is not in the output), or fail before anything is copied or moved" schema:"enum=replace|skip|fail,default=fail"`
}

// errSkipped marks a file that exists in the target and is skipped (ifExists: skip).
var errSkipped = fileops.ErrSkipped

// checkIfExists checks the value of ifExists of file.copy and file.move.
func (t *transfer) checkIfExists() error {
	switch t.IfExists {
	case "", "replace", "skip", "fail":
		return nil
	}
	if strings.Contains(t.IfExists, "${") {
		return nil
	}
	return fmt.Errorf("invalid ifExists %q (expected replace, skip or fail)", t.IfExists)
}

// targets pairs each source with its destination through the shared core (verb copy or
// move): several sources (wildcards) and targets ending with \ or / go into the target
// folder; a single file or folder becomes the target. Existing targets are reported before
// anything is copied or moved, so that a conflict does not leave a half-done transfer.
func (t *transfer) targets(ctx context.Context, tree *fileops.Tree, verb string) ([]fileops.MovePair, error) {
	if t.Target == "" {
		return nil, errors.New("no target given")
	}
	target := paths.Resolve(ctx, t.Target)
	if endsWithSeparator(t.Target) && !endsWithSeparator(target) {
		target += string(filepath.Separator) // paths.Resolve cleans it away
	}
	found, err := find(tree, paths.Resolve(ctx, t.Source))
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("no file or folder matches %q", t.Source)
	}
	return tree.Targets(found, t.Source, target, t.IfExists, verb)
}

// copyPath copies a file, or a folder with everything in it; it returns the files written.
func copyPath(ctx context.Context, src, dst, ifExists string) ([]string, error) {
	info, err := os.Stat(src)
	if err != nil {
		return nil, fmt.Errorf("cannot read %q: %w", src, plain(err))
	}
	if !info.IsDir() {
		if err := copyFile(ctx, src, dst, info, ifExists); err != nil {
			if errors.Is(err, errSkipped) {
				return nil, nil
			}
			return nil, err
		}
		return []string{dst}, nil
	}
	if within(dst, src) {
		return nil, fmt.Errorf("cannot copy %q into itself (%q)", src, dst)
	}
	var written []string
	err = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("cannot read %q: %w", p, plain(err))
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("cannot create folder %q: %w", target, plain(err))
			}
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return fmt.Errorf("cannot read %q: %w", p, plain(err))
		}
		if err := copyFile(ctx, p, target, fi, ifExists); err != nil {
			if errors.Is(err, errSkipped) {
				return nil
			}
			return err
		}
		written = append(written, target)
		return nil
	})
	return written, err
}

// within reports whether path lies inside (or is) dir.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// copyFile copies one file via a temporary file, keeps its modification time and
// stops between blocks when the run is cancelled.
func copyFile(ctx context.Context, src, dst string, info fs.FileInfo, ifExists string) error {
	if !info.Mode().IsRegular() {
		return fmt.Errorf("cannot copy %q: not a regular file", src)
	}
	d := Dest{Path: dst, IfExists: ifExists, Verb: "copy", Source: src, Modified: info.ModTime()}
	return d.Write(func(w io.Writer) error {
		in, err := os.Open(src)
		if err != nil {
			return fmt.Errorf("cannot open %q: %w", src, plain(err))
		}
		defer func() { _ = in.Close() }()
		if _, err := io.Copy(w, ctxReader{ctx, in}); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("cannot copy %q to %q: %w", src, dst, plain(err))
		}
		return nil
	})
}

// ctxReader stops reading when the context is cancelled.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (r ctxReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

// fileInfo describes a file or folder for result.output of file.list.
func fileInfo(path string, info fs.FileInfo) map[string]any {
	return map[string]any{
		"path":     path,
		"name":     info.Name(),
		"size":     info.Size(),
		"modified": info.ModTime().Truncate(time.Second),
		"folder":   info.IsDir(),
	}
}

// sizeOr is the size as written, or the default for an empty one.
func sizeOr(text, fallback string) string {
	if strings.TrimSpace(text) == "" {
		return fallback
	}
	return text
}
