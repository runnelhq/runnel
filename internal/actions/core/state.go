package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/state"
)

// core.get-state and core.set-state keep a value from one run to the next (ADR 0036),
// e.g. up to which point in time rows were loaded. A value set counts only once the whole
// run has succeeded; a run that fails leaves the state as it was.
var getStateDefinition = action.Definition{
	Type:        "core.get-state",
	Category:    action.CategoryGeneral,
	Reach:       action.Inside,
	Label:       "Get State",
	Description: "Reads a value that an earlier run has kept with core.set-state",
	Example:     "key: orders.changed\ntype: datetime\ndefault: \"2020-01-01T00:00:00Z\"\n",
	Config:      getState{},
	New:         newGetState,
	Reference: action.Reference{
		Outputs: []action.OutputField{
			{Name: "output.value", Type: "any", Description: "The value, converted to type; default if there is none yet, null without default"},
			{Name: "output.found", Type: "boolean", Description: "Whether there is a value; false: value is the default"},
			{Name: "output.updated", Type: "datetime", Description: "When the value was set; null if there is none"},
		},
		Errors: "Fails when the value does not match type, the state cannot be read, or the workflow belongs to no project.",
		Limits: []string{
			"The state belongs to the project and the environment of the run.",
			"Runs from the editor read it or, if chosen in the run dialog, start with an empty one like tests.",
		},
	},
}

type getState struct {
	Key     string `json:"key" doc:"Name of the value, the same as in core.set-state; for the whole project, so best with its subject, e.g. orders.changed" schema:"required,example=orders.changed"`
	Type    string `json:"type" doc:"Type the value and the default are converted to" schema:"enum=string|int|decimal|float|bool|date|datetime|json,default=string"`
	Default any    `json:"default" doc:"Value as long as there is none, e.g. in the first run; empty: null"`
}

func newGetState(with map[string]any) (action.Action, error) {
	a := &getState{}
	if err := action.DecodeConfig(with, a); err != nil {
		return nil, err
	}
	if !model.IsDynamic(a.Type) && !model.ValueType(a.Type).Valid() {
		return nil, fmt.Errorf("invalid type %q", a.Type)
	}
	return a, checkStateKey(a.Key)
}

func (a *getState) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	e, found, err := ec.State.Get(ctx, a.Key)
	if err != nil {
		return action.Result{}, err
	}
	out := map[string]any{"value": nil, "found": found, "updated": nil}
	v := a.Default
	if found {
		v, out["updated"] = e.Value, e.Updated
	}
	if v != nil {
		typ := model.ValueType(a.Type)
		if out["value"], err = convertValue(typ, v); err != nil {
			if !found {
				return action.Result{}, fmt.Errorf("default: %w", err)
			}
			return action.Result{}, valueError(a.Key, typ, v, err)
		}
	}
	if found {
		ec.Logf(slog.LevelDebug, "state %q is from %s", a.Key, e.Updated.Local().Format("2006-01-02 15:04:05"))
	} else {
		ec.Logf(slog.LevelDebug, "state %q has no value yet", a.Key)
	}
	return action.Result{Output: out}, nil
}

var setStateDefinition = action.Definition{
	Type:        "core.set-state",
	Category:    action.CategoryGeneral,
	Reach:       action.Inside,
	Label:       "Set State",
	Description: "Keeps a value for the next runs, once this run has succeeded",
	Example:     "key: orders.changed\nvalue: \"{{ results.until.output.value }}\"\n",
	Config:      setState{},
	New:         newSetState,
	Reference: action.Reference{
		Outputs: []action.OutputField{{Name: "output.key", Type: "string", Description: "The key"}},
		Errors: "Fails when value is null, too large or contains a secret, there are too many keys, or the workflow belongs to no project. " +
			"The run fails at its end when the state cannot be stored, or when another run has changed a key that this run has read and set.",
		Limits: []string{
			"The value counts once the whole run has succeeded, also in a called workflow; a run that fails keeps the old one.",
			"A run whose errors are handled has succeeded, so place this action after the last step that must have worked.",
			"After a crash the next run may load the same data again, so write it with db.upsert.",
			"Runs with --no-state and in tests store nothing, runs from the editor only if chosen in the run dialog.",
			"64 KB per value, 10,000 keys per project and environment.",
		},
	},
}

type setState struct {
	Key   string `json:"key" doc:"Name of the value, for the whole project, so best with its subject, e.g. orders.changed; letters, digits, '.', '_' and '-'" schema:"required,example=orders.changed"`
	Value any    `json:"value" doc:"The value to keep; an expression keeps its type, e.g. a point in time" schema:"required"`
}

func newSetState(with map[string]any) (action.Action, error) {
	if v, ok := with["value"]; ok && v == nil {
		return nil, errors.New("value is null; an empty state would load everything again")
	}
	a := &setState{}
	if err := action.DecodeConfig(with, a); err != nil {
		return nil, err
	}
	return a, checkStateKey(a.Key)
}

func (a *setState) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	if err := ec.State.Set(ctx, a.Key, a.Value); err != nil {
		return action.Result{}, err
	}
	ec.Logf(slog.LevelDebug, "state %q is set once the run has succeeded", a.Key)
	return action.Result{Output: map[string]any{"key": a.Key}}, nil
}

// checkStateKey checks a key that is not from a variable or an expression still to come.
func checkStateKey(key string) error {
	if model.IsDynamic(key) {
		return nil
	}
	return state.CheckKey(key)
}
