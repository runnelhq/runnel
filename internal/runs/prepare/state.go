package prepare

import (
	"cmp"
	"context"
	"log/slog"

	"github.com/runnelhq/runnel/internal/state"
)

// finisher stores the state of an outer run when it has succeeded.
type finisher func(ctx context.Context, log func(slog.Level, string)) error

// outerState returns the state of a run (ADR 0036): called is that of a called workflow or
// pipeline, whose caller stores it; an outer run of a project gets one of its own and what
// stores it.
func outerState(called *state.State, cfg state.Config, projectDir string, run state.Run) (*state.State, finisher) {
	if called != nil || projectDir == "" {
		return called, nil
	}
	run.Path = cmp.Or(cfg.Path, run.Path)
	s := state.New(cfg, run)
	return s, s.Finish
}
