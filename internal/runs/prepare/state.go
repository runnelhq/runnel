package prepare

import (
	"cmp"
	"context"
	"log/slog"

	"github.com/runnelhq/runnel/internal/state"
)

// starter notes in the log how the state of an outer run starts.
type starter func(log func(slog.Level, string))

// finisher stores the state of an outer run when it has succeeded.
type finisher func(ctx context.Context, log func(slog.Level, string)) error

// outerState returns the state of a run (ADR 0036): called is that of a called workflow or
// pipeline, whose caller stores it; an outer run of a project gets one of its own and what
// is to be done with it at the start and the end.
func outerState(called *state.State, cfg state.Config, projectDir string, run state.Run) (*state.State, starter, finisher) {
	if called != nil || projectDir == "" {
		return called, nil, nil
	}
	run.Path = cmp.Or(cfg.Path, run.Path)
	s := state.New(cfg, run)
	return s, s.Start, s.Finish
}
