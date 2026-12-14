package cli

import (
	"fmt"
	"path/filepath"

	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/model"
)

// isActionFile reports whether a file is a composite action (*.action.yaml, ADR 0034).
func isActionFile(file string) bool {
	return model.KindOf(file) == model.KindAction
}

// action checks a composite action file: its fields and links, and against the action
// types of its project its content, circles with other composite actions and fixed paths
// (ADR 0034). The composite actions of a project are checked once, together.
func (v *validator) action(file string) error {
	root, found, err := model.FindProjectDir(filepath.Dir(file))
	if err != nil {
		return err
	}
	if !found {
		v.report(model.Errors{{File: filepath.ToSlash(file), Msg: fmt.Sprintf("a composite action needs a project: no %s in its folder or above", model.ProjectFile)}})
		return nil
	}
	errs, seen := v.composites[root]
	if !seen {
		if errs, err = check.CompositeActions(v.registry, root, v.scan(root)); err != nil {
			return err
		}
		v.composites[root] = errs
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return err
	}
	var own model.Errors
	for _, e := range errs {
		if e.File != "" && filepath.Clean(filepath.FromSlash(e.File)) == abs {
			x := *e
			x.File = filepath.ToSlash(file) // as given, like the messages of other files
			own = append(own, &x)
		}
	}
	v.report(own)
	return nil
}
