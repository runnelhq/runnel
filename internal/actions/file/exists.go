package file

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/fileops"
	"github.com/runnelhq/runnel/internal/paths"
)

// file.exists succeeds if a file or folder exists and fails otherwise, so that the
// workflow can branch with success and failure links. Output: the matching paths.
var existsDefinition = action.Definition{
	Type:        "file.exists",
	Category:    action.CategoryFiles,
	Reach:       action.Outside,
	Label:       "File Exists",
	Description: "Checks whether files or folders exist; output: the matching paths",
	Example:     "path: inbox/orders-*.csv\ninclude: files\n",
	Config:      exists{},
	New:         newExists,
	Reference: action.Reference{
		Outputs: []action.OutputField{{Name: "output", Type: "list", Description: "Paths of the matching files or folders, sorted"}},
		Errors:  "Fails when nothing of the kind matches the path, so that success and failure links can branch, and when the folder cannot be read.",
	},
}

type exists struct {
	Path string `json:"path" doc:"File or folder, relative to the project folder or absolute; wildcards are allowed in the name, e.g. *.csv" schema:"required,example=C:\\in\\*.csv,path"`
	// Include is called as in file.list (R5b, before: kind any|file|folder).
	Include string `json:"include" doc:"What has to exist: files, folders or all (both)" schema:"enum=all|files|folders,default=all"`
}

func newExists(with map[string]any) (action.Action, error) {
	a := &exists{}
	if err := action.DecodeConfig(with, a); err != nil {
		return nil, err
	}
	if strings.Contains(a.Include, "${") || strings.Contains(a.Include, "{{") {
		return a, nil // checked once it is resolved
	}
	_, err := fileops.KindOf(a.Include)
	return a, err
}

func (a *exists) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	if err := ctx.Err(); err != nil {
		return action.Result{}, err
	}
	kind, err := fileops.KindOf(a.Include)
	if err != nil {
		return action.Result{}, err
	}
	found, err := local().MatchKind(paths.Resolve(ctx, a.Path), kind, 0)
	if err != nil {
		return action.Result{}, err
	}
	if len(found) == 0 {
		return action.Result{Output: []any{}}, fmt.Errorf("no %s matches %q", fileops.KindName(kind), a.Path)
	}
	ec.Logf(slog.LevelDebug, "found %d %s for %s", len(found), fileops.KindNames(kind, len(found)), a.Path)
	return action.Result{Output: list(found)}, nil
}
