package file

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/fileops"
)

// file.move moves files or folders, with the same rules as file.copy. Within a drive
// it renames; across drives it copies and then deletes the source. Output: the new
// paths (of the moved files and folders).
var moveDefinition = action.Definition{
	Type:        "file.move",
	Category:    action.CategoryFiles,
	Reach:       action.Outside,
	Label:       "Move Files",
	Description: "Moves files or folders; output: the new paths",
	Example:     "source: inbox/orders.csv\ntarget: done/\n",
	Config:      transfer{},
	New:         newMove,
	Reference: action.Reference{
		Outputs: []action.OutputField{{Name: "output", Type: "list", Description: "New paths of the moved files and folders, without skipped ones"}},
		Errors:  "Fails when nothing matches the source, and with ifExists: fail (the default) when a file exists in the target, checked before anything is moved; also when a copied source across drives cannot be deleted.",
	},
}

type moveAction struct{ transfer }

func newMove(with map[string]any) (action.Action, error) {
	a := &moveAction{}
	if err := action.DecodeConfig(with, &a.transfer); err != nil {
		return nil, err
	}
	return a, a.checkIfExists()
}

func (a *moveAction) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	if err := ctx.Err(); err != nil {
		return action.Result{}, err
	}
	tree := local()
	pairs, err := a.targets(ctx, tree, "move")
	if err != nil {
		return action.Result{}, err
	}
	var moved []string
	for _, p := range pairs {
		if err := ctx.Err(); err != nil {
			return action.Result{Output: list(moved)}, err
		}
		ec.Logf(slog.LevelDebug, "moving %s to %s", p.From, p.To)
		err := move(ctx, tree, p, a.IfExists)
		if errors.Is(err, errSkipped) {
			continue
		}
		if err != nil {
			return action.Result{Output: list(moved)}, err
		}
		moved = append(moved, p.To)
	}
	ec.Logf(slog.LevelInfo, "moved %d %s to %s", len(moved), plural(len(moved), "item"), a.Target)
	return action.Result{Output: list(moved)}, nil
}

// movePath moves a file or folder (move).
func movePath(ctx context.Context, src, dst, ifExists string) error {
	return move(ctx, local(), fileops.MovePair{From: src, To: dst, Dir: isFolder(src)}, ifExists)
}

// move moves an entry through the shared core, which checks the target once more:
// things may have changed since the check of all pairs. Across drives and shares it
// copies, then deletes the source.
func move(ctx context.Context, tree *fileops.Tree, p fileops.MovePair, ifExists string) error {
	err := tree.Move(p, ifExists)
	if !errors.As(err, new(otherVolume)) {
		return err
	}
	if _, err := copyPath(ctx, p.From, p.To, ifExists); err != nil {
		return err
	}
	if err := os.RemoveAll(p.From); err != nil {
		return fmt.Errorf("copied %q to %q, but cannot delete the source: %w", p.From, p.To, plain(err))
	}
	return nil
}
