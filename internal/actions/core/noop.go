package core

import (
	"context"
	"errors"

	"github.com/runnelhq/runnel/internal/action"
)

// noop is an action that does nothing and always succeeds (core.start, core.dummy).
type noop struct{}

// newNoop returns the New of an action of type typ that has no configuration.
func newNoop(typ string) func(with map[string]any) (action.Action, error) {
	return func(with map[string]any) (action.Action, error) {
		if len(with) > 0 {
			return nil, errors.New(typ + " has no configuration")
		}
		return noop{}, nil
	}
}

func (noop) Execute(context.Context, *action.ExecContext) (action.Result, error) {
	return action.Result{}, nil
}
