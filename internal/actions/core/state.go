package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/state"
	"github.com/runnelhq/runnel/internal/vars"
)

// core.get-state and core.set-state keep a value from one run to the next (ADR 0036),
// e.g. up to which point in time rows were loaded. A value set counts only once the whole
// run has succeeded; a run that fails leaves the state as it was.
var getStateDefinition = action.Definition{
	Type:        model.GetStateType,
	Category:    action.CategoryGeneral,
	Reach:       action.Inside,
	Label:       "Get State",
	Description: "Reads one or more values that an earlier run has kept with core.set-state",
	Example:     "key: orders.changed\ntype: datetime\ndefault: \"2020-01-01T00:00:00Z\"\n",
	Config:      getState{},
	New:         newGetState,
	Reference: action.Reference{
		Outputs: []action.OutputField{
			{Name: "output.value", Type: "any", Description: "The value, converted to type; default if there is none yet, null without default"},
			{Name: "output.found", Type: "boolean", Description: "Whether there is a value; false: value is the default"},
			{Name: "output.updated", Type: "datetime", Description: "When the value was set; null if there is none"},
			{Name: "output.values.<values[].name>", Type: "any", Description: "With values: each value by its name, converted to its type"},
			{Name: "output.found.<values[].name>", Type: "boolean", Description: "With values: whether there is a value"},
			{Name: "output.updated.<values[].name>", Type: "datetime", Description: "With values: when the value was set; null if there is none"},
		},
		Errors: "Fails when the value does not match type, the state cannot be read, or the workflow belongs to no project.",
		Limits: []string{
			"The state belongs to the project and the environment of the run.",
			"Runs from the editor read it or, if chosen in the run dialog, start with an empty one like tests.",
		},
	},
}

type getState struct {
	Key     string      `json:"key" doc:"Name of the value, the same as in core.set-state; for the whole project, so best with its subject, e.g. orders.changed. For several values use values instead" schema:"format=runnel-state-key,example=orders.changed"`
	Type    string      `json:"type" doc:"Type the value and the default are converted to" schema:"enum=string|int|decimal|float|bool|date|datetime|json,default=string"`
	Default any         `json:"default" doc:"Value as long as there is none, e.g. in the first run; empty: null"`
	Values  []stateRead `json:"values" doc:"Several values at once instead of key, type and default, read as results.<id>.output.values.<name>"`
}

// stateRead is a value of core.get-state with values.
type stateRead struct {
	Name    string `json:"name" doc:"Name in the result: results.<id>.output.values.<name> (letters, digits and _)" schema:"required,example=since"`
	Key     string `json:"key" doc:"Name of the value in the state, the same as in core.set-state" schema:"required,format=runnel-state-key,example=orders.changed"`
	Type    string `json:"type" doc:"Type the value and the default are converted to" schema:"enum=string|int|decimal|float|bool|date|datetime|json,default=string"`
	Default any    `json:"default" doc:"Value as long as there is none, e.g. in the first run; empty: null"`
}

func newGetState(with map[string]any) (action.Action, error) {
	a := &getState{}
	if err := action.DecodeConfig(with, a); err != nil {
		return nil, err
	}
	single := a.Key != "" || a.Type != "" || a.Default != nil
	if err := oneForm(a.Key, single, len(a.Values), "key, type or default"); err != nil {
		return nil, err
	}
	if len(a.Values) == 0 {
		return a, stateRead{Key: a.Key, Type: a.Type}.check()
	}
	seen := map[string]bool{}
	for i, v := range a.Values {
		if !vars.ValidName(v.Name) {
			return nil, fmt.Errorf("values[%d]: invalid value name %q (letters, digits and _, not starting with a digit)", i, v.Name)
		}
		if seen[v.Name] {
			return nil, fmt.Errorf("values[%d]: duplicate value %q", i, v.Name)
		}
		seen[v.Name] = true
		if err := v.check(); err != nil {
			return nil, fmt.Errorf("values[%d]: %w", i, err)
		}
	}
	return a, nil
}

// oneForm checks that a state action has either a key or a list of values, not both.
func oneForm(key string, single bool, values int, fields string) error {
	switch {
	case values > 0 && single:
		return fmt.Errorf("field \"values\" cannot be used together with %s; put them into the entries", fields)
	case values == 0 && key == "":
		return errors.New(`missing field "key" (or a list in "values" for several values)`)
	}
	return nil
}

func (r stateRead) check() error {
	if !model.IsDynamic(r.Type) && !model.ValueType(r.Type).Valid() {
		return fmt.Errorf("invalid type %q", r.Type)
	}
	return checkStateKey(r.Key)
}

func (a *getState) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	reads := a.Values
	if len(reads) == 0 {
		reads = []stateRead{{Key: a.Key, Type: a.Type, Default: a.Default}}
	}
	keys := make([]string, len(reads))
	for i, r := range reads {
		keys[i] = r.Key
	}
	entries, err := ec.State.GetAll(ctx, keys)
	if err != nil {
		return action.Result{}, err
	}
	values, found, updated := map[string]any{}, map[string]any{}, map[string]any{}
	for _, r := range reads {
		e, ok := entries[r.Key]
		if values[r.Name], err = r.value(e, ok); err != nil {
			return action.Result{}, err
		}
		found[r.Name], updated[r.Name] = ok, nil
		if ok {
			updated[r.Name] = e.Updated
			ec.Logf(slog.LevelDebug, "state %q is from %s", r.Key, e.Updated.Local().Format("2006-01-02 15:04:05"))
		} else {
			ec.Logf(slog.LevelDebug, "state %q has no value yet", r.Key)
		}
	}
	if len(a.Values) == 0 {
		return action.Result{Output: map[string]any{"value": values[""], "found": found[""], "updated": updated[""]}}, nil
	}
	return action.Result{Output: map[string]any{"values": values, "found": found, "updated": updated}}, nil
}

// value returns the stored value, else the default, in the type; null without both.
func (r stateRead) value(e state.Entry, found bool) (any, error) {
	v := r.Default
	if found {
		v = e.Value
	}
	if v == nil {
		return nil, nil
	}
	typ := model.ValueType(r.Type)
	out, err := convertValue(typ, v)
	switch {
	case err == nil:
		return out, nil
	case found:
		return nil, valueError(r.Key, typ, v, err)
	case r.Name != "":
		return nil, fmt.Errorf("default of %q: %w", r.Name, err)
	}
	return nil, fmt.Errorf("default: %w", err)
}

var setStateDefinition = action.Definition{
	Type:        model.SetStateType,
	Category:    action.CategoryGeneral,
	Reach:       action.Inside,
	Label:       "Set State",
	Description: "Keeps one or more values for the next runs, once this run has succeeded",
	Example:     "key: orders.changed\nvalue: \"{{ results.until.output.value }}\"\n",
	Config:      setState{},
	New:         newSetState,
	Reference: action.Reference{
		Outputs: []action.OutputField{
			{Name: "output.key", Type: "string", Description: "The key"},
			{Name: "output.keys", Type: "list", Description: "With values: the keys, in order"},
		},
		Errors: "Fails when a value is null, too large or contains a secret, there are too many keys, or the workflow belongs to no project. " +
			"The run fails at its end when the state cannot be stored, or when another run has changed a key that this run has read and set.",
		Limits: []string{
			"The value counts once the whole run has succeeded, also in a called workflow; a run that fails keeps the old one.",
			"With values, all of them count or none.",
			"A run whose errors are handled has succeeded, so place this action after the last step that must have worked.",
			"After a crash the next run may load the same data again, so write it with db.upsert.",
			"Runs with --no-state and in tests store nothing, runs from the editor only if chosen in the run dialog.",
			"64 KB per value, 10,000 keys per project and environment.",
		},
	},
}

type setState struct {
	Key    string       `json:"key" doc:"Name of the value, for the whole project, so best with its subject, e.g. orders.changed; letters, digits, '.', '_' and '-'. For several values use values instead" schema:"format=runnel-state-key,example=orders.changed"`
	Value  any          `json:"value" doc:"The value to keep; an expression keeps its type, e.g. a point in time"`
	Values []stateWrite `json:"values" doc:"Several values at once instead of key and value"`
}

// stateWrite is a value of core.set-state with values.
type stateWrite struct {
	Key   string `json:"key" doc:"Name of the value, for the whole project, e.g. orders.changed" schema:"required,format=runnel-state-key,example=orders.changed"`
	Value any    `json:"value" doc:"The value to keep; an expression keeps its type, e.g. a point in time" schema:"required"`
}

var errNullState = errors.New("value is null; an empty state would load everything again")

func newSetState(with map[string]any) (action.Action, error) {
	value, hasValue := with["value"]
	if hasValue && value == nil {
		return nil, errNullState
	}
	if list, ok := with["values"].([]any); ok {
		for i, item := range list {
			m, _ := item.(map[string]any)
			if v, ok := m["value"]; ok && v == nil {
				return nil, fmt.Errorf("values[%d]: %w", i, errNullState)
			}
		}
	}
	a := &setState{}
	if err := action.DecodeConfig(with, a); err != nil {
		return nil, err
	}
	if err := oneForm(a.Key, a.Key != "" || hasValue, len(a.Values), "key or value"); err != nil {
		return nil, err
	}
	if len(a.Values) == 0 {
		if !hasValue {
			return nil, errors.New(`missing required field "value"`)
		}
		return a, checkStateKey(a.Key)
	}
	seen := map[string]bool{}
	for i, v := range a.Values {
		if err := checkStateKey(v.Key); err != nil {
			return nil, fmt.Errorf("values[%d]: %w", i, err)
		}
		// Keys from expressions are compared when the action runs.
		if seen[v.Key] && !model.IsDynamic(v.Key) {
			return nil, fmt.Errorf("values[%d]: key %q is set twice", i, v.Key)
		}
		seen[v.Key] = true
	}
	return a, nil
}

func (a *setState) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	values := []state.Setting{{Key: a.Key, Value: a.Value}}
	if len(a.Values) > 0 {
		values = values[:0]
		for _, v := range a.Values {
			values = append(values, state.Setting(v))
		}
	}
	if err := ec.State.SetAll(ctx, values); err != nil {
		return action.Result{}, err
	}
	keys := make([]any, len(values))
	for i, v := range values {
		keys[i] = v.Key
		ec.Logf(slog.LevelDebug, "state %q is set once the run has succeeded", v.Key)
	}
	if len(a.Values) == 0 {
		return action.Result{Output: map[string]any{"key": a.Key}}, nil
	}
	return action.Result{Output: map[string]any{"keys": keys}}, nil
}

// checkStateKey checks a key that is not from a variable or an expression still to come.
func checkStateKey(key string) error {
	if model.IsDynamic(key) {
		return nil
	}
	return state.CheckKey(key)
}
