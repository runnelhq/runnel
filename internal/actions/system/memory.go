package system

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/runnelhq/runnel/internal/action"
)

// system.memory measures the main memory.
func memoryDefinition(src source) action.Definition {
	return action.Definition{
		Type:        "system.memory",
		Category:    action.CategoryGeneral,
		Reach:       action.Outside,
		Label:       "Memory",
		Description: "Measures how much main memory of this computer is used",
		New: func(with map[string]any) (action.Action, error) {
			return memoryAction{src}, action.DecodeConfig(with, &struct{}{})
		},
		Reference: action.Reference{
			Outputs: []action.OutputField{
				{Name: "output.used", Type: "integer", Description: "Used memory in bytes, without what the system can free at once such as the cache of files"},
				{Name: "output.total", Type: "integer", Description: "Main memory in bytes"},
				{Name: "output.percent", Type: "number", Description: "Used memory in percent, to one decimal place"},
			},
			Errors: "Fails when the system does not give the values.",
			Limits: []string{"In a container, the values are those of the computer it runs on, not the limit of the container."},
		},
	}
}

type memoryAction struct{ src source }

func (a memoryAction) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	if err := ctx.Err(); err != nil {
		return action.Result{}, err
	}
	used, total, err := a.src.Memory()
	if err != nil {
		return action.Result{}, fmt.Errorf("cannot measure the memory: %w", err)
	}
	percent := round(100 * float64(used) / float64(total))
	ec.Logf(slog.LevelInfo, "memory: %.1f %% used (%.1f of %.1f GB)", percent, gigabytes(used), gigabytes(total))
	return action.Result{Output: map[string]any{"used": int64(used), "total": int64(total), "percent": percent}}, nil //nolint:gosec // no computer has 8 EB
}
