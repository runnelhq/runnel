package fileops

import (
	"fmt"
	"path"
	"strings"
)

// MovePair is an entry and its new path.
type MovePair struct {
	From, To string
	Dir      bool
}

// Targets pairs each found entry of source with its new path under target and reports
// conflicts before anything is moved (as file.move): into the folder target when source
// has wildcards, target ends with / or is a folder (and the entry is none).
func (t *Tree) Targets(found []Entry, source, target, ifExists string) ([]MovePair, error) {
	info, err := t.Stat(target)
	if err != nil {
		return nil, err
	}
	intoFolder := HasWildcard(source) || strings.HasSuffix(target, "/") || info != nil && info.IsDir() && !found[0].Info.IsDir()
	pairs := make([]MovePair, len(found))
	for i, e := range found {
		dst := target
		if intoFolder {
			name := path.Base(e.Path)
			if !SafeName(name) {
				return nil, fmt.Errorf("cannot move %q: the server sent the unsafe name %q", e.Path, name)
			}
			dst = path.Join(target, name)
		}
		if path.Clean(e.Path) == path.Clean(dst) {
			return nil, fmt.Errorf("%q and %q are the same", e.Path, dst)
		}
		pairs[i] = MovePair{From: e.Path, To: dst, Dir: e.Info.IsDir()}
		existing, err := t.Stat(dst)
		if err != nil {
			return nil, err
		}
		switch {
		case existing == nil:
		case existing.IsDir():
			return nil, fmt.Errorf("cannot move %q: %q already exists as a folder%s", e.Path, dst, t.Where)
		case e.Info.IsDir():
			return nil, fmt.Errorf("cannot move %q: a file %q exists%s", e.Path, dst, t.Where)
		case ifExists == "" || ifExists == "fail":
			return nil, fmt.Errorf("cannot move %q: %q already exists%s (set ifExists: replace or skip)", e.Path, dst, t.Where)
		}
	}
	return pairs, nil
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
	if src := path.Clean(p.From); p.Dir && strings.HasPrefix(path.Clean(p.To), src+"/") {
		return fmt.Errorf("cannot move %q into itself (%q)", p.From, p.To)
	}
	if dir := path.Dir(p.To); dir != "." {
		if err := t.FS.MkdirAll(dir); err != nil {
			return fmt.Errorf("cannot create folder %q%s: %w", dir, t.Where, t.plain(err))
		}
	}
	if err := t.FS.Rename(p.From, p.To, existing != nil); err != nil {
		return fmt.Errorf("cannot move %q to %q%s: %w", p.From, p.To, t.Where, t.plain(err))
	}
	return nil
}
