package fileops

import (
	"fmt"
	"io/fs"
)

// MovePair is an entry and its new path.
type MovePair struct {
	From, To string
	Dir      bool
}

// Targets pairs each found entry of source with its new path under target and reports
// conflicts before anything is copied or moved (verb copy or move, as file.copy and
// file.move): into the folder target when source has wildcards, target ends with a
// separator or is a folder (and the entry is none). A folder copied onto a folder goes
// into it.
func (t *Tree) Targets(found []Entry, source, target, ifExists, verb string) ([]MovePair, error) {
	info, err := t.Stat(target)
	if err != nil {
		return nil, err
	}
	intoFolder := t.hasWildcard(source) || t.endsWithSeparator(target) || info != nil && info.IsDir() && !found[0].Info.IsDir()
	pairs := make([]MovePair, len(found))
	for i, e := range found {
		dst := target
		if intoFolder {
			name := t.base(e.Path)
			if !t.safeName(name) {
				return nil, fmt.Errorf("cannot %s %q: the server sent the unsafe name %q", verb, e.Path, name)
			}
			dst = t.join(target, name)
		}
		if t.same(e.Path, dst) {
			return nil, fmt.Errorf("%q and %q are the same", e.Path, dst)
		}
		pairs[i] = MovePair{From: e.Path, To: dst, Dir: e.Info.IsDir()}
		existing, err := t.Stat(dst)
		if err != nil {
			return nil, err
		}
		if err := t.conflict(e, dst, existing, ifExists, verb); err != nil {
			return nil, err
		}
	}
	return pairs, nil
}

// conflict reports an existing target that stops a copy or move.
func (t *Tree) conflict(e Entry, dst string, existing fs.FileInfo, ifExists, verb string) error {
	switch {
	case existing == nil:
	case existing.IsDir() && e.Info.IsDir() && verb != "move":
		// the content is copied into the folder; conflicts show file by file
	case existing.IsDir():
		return fmt.Errorf("cannot %s %q: %q already exists as a folder%s", verb, e.Path, dst, t.Where)
	case e.Info.IsDir():
		return fmt.Errorf("cannot %s %q: a file %q exists%s", verb, e.Path, dst, t.Where)
	case ifExists == "" || ifExists == "fail":
		return fmt.Errorf("cannot %s %q: %q already exists%s (set ifExists: replace or skip)", verb, e.Path, dst, t.Where)
	}
	return nil
}

// SameFiler is a file system that recognises two paths of the same file, e.g. through a
// link or in another case on Windows (os.SameFile).
type SameFiler interface {
	SameFile(a, b string) bool
}

// same reports whether two paths name the same entry.
func (t *Tree) same(a, b string) bool {
	if t.clean(a) == t.clean(b) {
		return true
	}
	sf, ok := t.FS.(SameFiler)
	return ok && sf.SameFile(a, b)
}

// Move renames one entry; with ifExists skip an existing target is ErrSkipped.
func (t *Tree) Move(p MovePair, ifExists string) error {
	existing, err := t.Stat(p.To)
	if err != nil {
		return err
	}
	if existing != nil {
		switch {
		case existing.IsDir():
			return fmt.Errorf("cannot move %q: %q already exists as a folder%s", p.From, p.To, t.Where)
		case ifExists == "skip":
			return ErrSkipped // the source stays where it is
		case ifExists != "replace":
			return fmt.Errorf("cannot move %q: %q already exists%s (set ifExists: replace or skip)", p.From, p.To, t.Where)
		}
	}
	if p.Dir && t.within(p.To, p.From) {
		return fmt.Errorf("cannot move %q into itself (%q)", p.From, p.To)
	}
	if dir := t.dir(p.To); dir != "." {
		if err := t.FS.MkdirAll(dir); err != nil {
			return fmt.Errorf("cannot create folder %q%s: %w", dir, t.Where, t.plain(err))
		}
	}
	if err := t.FS.Rename(p.From, p.To, existing != nil); err != nil {
		return fmt.Errorf("cannot move %q to %q%s: %w", p.From, p.To, t.Where, t.plain(err))
	}
	return nil
}
