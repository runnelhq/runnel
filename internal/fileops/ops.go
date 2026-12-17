package fileops

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"
)

// Walk calls fn for the entries of a folder in the order of their paths, with the
// subfolders if recursive (like filepath.WalkDir). Links are not followed.
func (t *Tree) Walk(ctx context.Context, dir string, recursive bool, fn func(p string, info fs.FileInfo) error) error {
	entries, err := t.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		p := t.join(dir, e.Name())
		if err := fn(p, e); err != nil {
			return err
		}
		if e.IsDir() && recursive {
			if err := t.Walk(ctx, p, true, fn); err != nil {
				return err
			}
		}
	}
	return nil
}

// List returns the entries of a folder as maps with path, name, size, modified and folder,
// filtered by a wildcard pattern and include (files, folders or all); more than limit
// entries is an error.
func (t *Tree) List(ctx context.Context, folder, pattern string, recursive bool, include string, limit int) ([]any, error) {
	info, err := t.Stat(folder)
	if err != nil {
		return nil, err
	}
	if info == nil || !info.IsDir() {
		return nil, fmt.Errorf("folder %q does not exist%s", folder, t.Where)
	}
	entries := []any{}
	err = t.Walk(ctx, folder, recursive, func(p string, info fs.FileInfo) error {
		wanted := include == "all" || include == "folders" && info.IsDir() || include == "files" && !info.IsDir()
		if !wanted || !t.MatchName(pattern, info.Name()) {
			return nil
		}
		if limit > 0 && len(entries) == limit {
			return fmt.Errorf("%q has more than %d entries; narrow the list with pattern or without recursive", folder, limit)
		}
		entries = append(entries, map[string]any{
			"path":     p,
			"name":     info.Name(),
			"size":     info.Size(),
			"modified": info.ModTime().Truncate(time.Second),
			"folder":   info.IsDir(),
		})
		return nil
	})
	return entries, err
}

// KindOf checks the value of include of an exists action and returns the kind of
// MatchKind: file, folder or any.
func KindOf(include string) (string, error) {
	switch include {
	case "", "all":
		return "any", nil
	case "files", "folders":
		return strings.TrimSuffix(include, "s"), nil
	}
	return "", fmt.Errorf("invalid include %q (expected all, files or folders)", include)
}

// MatchKind matches a path and keeps only files, folders or both (kind file, folder or
// any); at most limit.
func (t *Tree) MatchKind(p, kind string, limit int) ([]string, error) {
	found, err := t.Find(p, true, limit)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range found {
		if kind == "file" && e.Info.IsDir() || kind == "folder" && !e.Info.IsDir() {
			continue
		}
		out = append(out, e.Path)
	}
	return out, nil
}

// KindName names a kind of MatchKind for messages.
func KindName(kind string) string {
	switch kind {
	case "file":
		return "file"
	case "folder":
		return "folder"
	}
	return "file or folder"
}

// KindNames is KindName for a number of entries, e.g. "2 files or folders".
func KindNames(kind string, n int) string {
	if n == 1 {
		return KindName(kind)
	}
	if kind == "file" || kind == "folder" {
		return kind + "s"
	}
	return "files or folders"
}

// Mkdir creates a folder with its parents; created is false if it exists already.
func (t *Tree) Mkdir(folder, given string) (created bool, err error) {
	info, err := t.Stat(folder)
	switch {
	case err != nil:
		return false, err
	case info != nil && !info.IsDir():
		return false, fmt.Errorf("cannot create folder %q: a file with this name exists%s", given, t.Where)
	case info != nil:
		return false, nil
	}
	mkdir := t.FS.MkdirAll
	if m, ok := t.FS.(DirMaker); ok {
		mkdir = m.MakeDir
	}
	if err := mkdir(folder); err != nil {
		return false, fmt.Errorf("cannot create folder %q%s: %w", given, t.Where, t.plain(err))
	}
	return true, nil
}

// RemoveAll deletes a file or link, or a folder with everything in it, without following
// links. Something deleted in the meantime is fine.
func (t *Tree) RemoveAll(ctx context.Context, p string, info fs.FileInfo) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var err error
	if !info.IsDir() {
		err = t.FS.Remove(p)
	} else {
		entries, rerr := t.ReadDir(p)
		if rerr != nil {
			return rerr
		}
		for _, e := range entries {
			if !t.safeName(e.Name()) {
				return fmt.Errorf("cannot delete %q: the server sent the unsafe name %q", p, e.Name())
			}
			if err := t.RemoveAll(ctx, t.join(p, e.Name()), e); err != nil {
				return err
			}
		}
		err = t.FS.RemoveDir(p)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("cannot delete %q%s: %w", p, t.Where, t.plain(err))
	}
	return nil
}

// List converts paths into a list for result.output.
func List(paths []string) []any {
	out := make([]any, len(paths))
	for i, p := range paths {
		out[i] = p
	}
	return out
}

// Plural adds an s to a word unless n is 1.
func Plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
