package fileops

import (
	"path"
	"path/filepath"
	"strings"
)

// The paths of a Tree are POSIX paths (package path), or with OSPaths those of the
// operating system (package path/filepath: drives, UNC paths and \ on Windows).

func (t *Tree) join(elem ...string) string {
	if t.Caps.OSPaths {
		return filepath.Join(elem...)
	}
	return path.Join(elem...)
}

func (t *Tree) split(p string) (dir, file string) {
	if t.Caps.OSPaths {
		return filepath.Split(p)
	}
	return path.Split(p)
}

func (t *Tree) base(p string) string {
	if t.Caps.OSPaths {
		return filepath.Base(p)
	}
	return path.Base(p)
}

func (t *Tree) dir(p string) string {
	if t.Caps.OSPaths {
		return filepath.Dir(p)
	}
	return path.Dir(p)
}

func (t *Tree) clean(p string) string {
	if t.Caps.OSPaths {
		return filepath.Clean(p)
	}
	return path.Clean(p)
}

// match is path.Match or filepath.Match (without \ as escape on Windows).
func (t *Tree) match(pattern, name string) (bool, error) {
	if t.Caps.OSPaths {
		return filepath.Match(pattern, name)
	}
	return path.Match(pattern, name)
}

// endsWithSeparator reports whether a path ends with a separator, i.e. names a folder.
func (t *Tree) endsWithSeparator(p string) bool {
	return strings.HasSuffix(p, "/") || t.Caps.OSPaths && strings.HasSuffix(p, string(filepath.Separator))
}

// within reports whether p lies inside the folder dir (not dir itself).
func (t *Tree) within(p, dir string) bool {
	p, dir = t.clean(p), t.clean(dir)
	if !t.Caps.OSPaths {
		return strings.HasPrefix(p, dir+"/")
	}
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// hasWildcard is HasWildcard for the paths of the Tree.
func (t *Tree) hasWildcard(p string) bool {
	return strings.ContainsAny(t.base(p), "*?[")
}

// safeName is SafeName for names of a file system that sends them; the names of the
// local system (OSPaths) are taken as they are, but for "", "." and "..".
func (t *Tree) safeName(name string) bool {
	if t.Caps.OSPaths {
		return name != "" && name != "." && name != ".."
	}
	return SafeName(name)
}
