// Package fileops holds what the actions on files share, whatever the file system (Q-FileFS,
// #511): finding entries by a path with wildcards, walking folders, deleting with content,
// creating folders and pairing entries with the targets of a move. The actions themselves
// (their fields, timeouts, connections and logs) stay in their packages; transfer.* uses
// it with the servers of its backends (sftp, ftps, ftp, m365, smb, s3, webdav, local).
//
// A Tree is a file system with what it can (Caps) and how its messages name it (Where,
// e.g. " on the server"). Paths are POSIX paths, or those of the operating system with
// Caps.OSPaths; a missing entry is fs.ErrNotExist.
package fileops

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
)

// FS is what the shared operations need from a file system.
type FS interface {
	Stat(p string) (fs.FileInfo, error)  // links count as what they point to where the system tells
	Lstat(p string) (fs.FileInfo, error) // links count as links
	ReadDir(dir string) ([]fs.FileInfo, error)
	MkdirAll(dir string) error
	Rename(from, to string, replace bool) error
	Remove(p string) error
	RemoveDir(p string) error
}

// DirMaker is a file system whose folders are there only through what is in them (S3):
// MkdirAll does nothing, and MakeDir creates an empty folder that stays visible
// (transfer.mkdir).
type DirMaker interface {
	MakeDir(dir string) error
}

// Caps are what a file system can or does differently from SFTP.
type Caps struct {
	// FoldCase: names that differ only in case are the same file (SharePoint, OneDrive,
	// Windows); wildcards then match ignoring case.
	FoldCase bool
	// OSPaths: paths are those of the operating system (path/filepath) instead of POSIX
	// paths, e.g. C:\in\a.csv or \\server\share on Windows (the local file system).
	OSPaths bool
}

// Tree is a file system for the shared operations.
type Tree struct {
	FS   FS
	Caps Caps
	// Where follows the paths in messages, e.g. " on the server"; empty for none.
	Where string
	// Plain returns the reason of an error of the file system without its prefixes; nil
	// keeps the error.
	Plain func(error) error
}

// Entry is a file, folder or link with what the file system reports about it.
type Entry struct {
	Path string
	Info fs.FileInfo
}

// ErrSkipped marks an entry that exists in the target and is skipped (ifExists: skip).
var ErrSkipped = errors.New("skipped")

func (t *Tree) plain(err error) error {
	if t.Plain == nil {
		return err
	}
	return t.Plain(err)
}

// Stat returns the entry of a path; a missing path is nil without error.
func (t *Tree) Stat(p string) (fs.FileInfo, error) {
	info, err := t.FS.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read %q%s: %w", p, t.Where, t.plain(err))
	}
	return info, nil
}

// ReadDir returns the entries of a folder sorted by name.
func (t *Tree) ReadDir(dir string) ([]fs.FileInfo, error) {
	entries, err := t.FS.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("cannot read folder %q%s: %w", dir, t.Where, t.plain(err))
	}
	// A library may pass the base of each name; "x/.." would still come through as "..".
	for _, e := range entries {
		if n := e.Name(); n == "" || n == "." || n == ".." || strings.Contains(n, "/") {
			return nil, fmt.Errorf("the server sent the unsafe name %q in folder %q", n, dir)
		}
	}
	slices.SortFunc(entries, func(a, b fs.FileInfo) int { return strings.Compare(a.Name(), b.Name()) })
	return entries, nil
}

// Lookup is Stat, or Lstat without follow: a missing path is nil without error.
func (t *Tree) Lookup(p string, follow bool) (fs.FileInfo, error) {
	if follow {
		return t.Stat(p)
	}
	info, err := t.FS.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read %q%s: %w", p, t.Where, t.plain(err))
	}
	return info, nil
}

// HasWildcard reports whether the last element of a path contains wildcards.
func HasWildcard(p string) bool {
	return strings.ContainsAny(path.Base(p), "*?[")
}

// SafeName reports whether a name from the file system is safe to join to a path: one
// element, not "." or "..", without / or \ (a separator on Windows servers).
func SafeName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`)
}

// MatchName reports whether a name matches a wildcard pattern (path.Match, or
// filepath.Match with OSPaths), ignoring case where the file system does (FoldCase).
func (t *Tree) MatchName(pattern, name string) bool {
	if t.Caps.FoldCase {
		pattern, name = strings.ToLower(pattern), strings.ToLower(name)
	}
	ok, _ := t.match(pattern, name)
	return ok
}

// Match returns the paths a path stands for, like file.Match: the path itself, or the
// entries of its folder whose names match the wildcards of its last element. Nothing found
// is no error.
func (t *Tree) Match(p string) ([]string, error) {
	found, err := t.Find(p, true, 0)
	out := make([]string, len(found))
	for i, e := range found {
		out[i] = e.Path
	}
	return out, err
}

// Find is Match with the entries: with follow, links count as what they point to (a broken
// link is missing); without, as links (delete and move act on the link itself). More than
// limit entries is an error (0: no limit).
func (t *Tree) Find(p string, follow bool, limit int) ([]Entry, error) {
	if strings.TrimSpace(p) == "" {
		return nil, errors.New("no path given")
	}
	if !t.hasWildcard(p) {
		info, err := t.Lookup(p, follow)
		if info == nil || err != nil {
			return nil, err
		}
		return []Entry{{p, info}}, nil
	}
	dir, pattern := t.split(p)
	if dir == "" {
		dir = "."
	}
	if _, err := t.match(pattern, ""); err != nil {
		return nil, fmt.Errorf("invalid wildcard pattern %q", pattern)
	}
	if info, err := t.Stat(dir); info == nil || err != nil {
		return nil, err
	}
	entries, err := t.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, e := range entries {
		if !t.MatchName(pattern, e.Name()) {
			continue
		}
		info := e
		if follow && e.Mode()&fs.ModeSymlink != 0 {
			if info, err = t.Stat(t.join(dir, e.Name())); err != nil {
				return nil, err
			}
			if info == nil {
				continue
			}
		}
		if limit > 0 && len(out) == limit {
			return nil, fmt.Errorf("more than %d entries%s match %q; narrow the pattern", limit, t.Where, p)
		}
		out = append(out, Entry{t.join(dir, e.Name()), info})
	}
	return out, nil
}
