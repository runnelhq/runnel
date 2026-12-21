package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/vars"
)

// core.set names values for the actions after it (S133a): each entry of values is
// evaluated once, in order, converted to its type and given as result.output.<name>.
// The value of an entry may use the values above it (values.<name>); the engine passes
// the list as written (option expressions) and the action evaluates it with
// ExecContext.Eval. There are no variables that change: a value is set once.
var setDefinition = action.Definition{
	Type:        model.SetType,
	Category:    action.CategoryGeneral,
	Reach:       action.Inside,
	Label:       "Set Values",
	Description: "Names values for the following actions, each converted to its type",
	Example: "values:\n  - name: from\n    type: date\n    value: \"{{ addMonths(today(), -1) }}\"\n" +
		"  - name: file\n    value: \"out/report-{{ formatDate(values.from, 'yyyy-MM') }}.xlsx\"\n",
	Config: setAction{},
	New:    newSet,
	Reference: action.Reference{
		Outputs: []action.OutputField{
			{Name: "output.<values[].name>", Type: "any", Description: "Each value by its name, converted to its type"},
		},
		Errors: "Fails when a value cannot be evaluated or converted to its type; the values after it are not evaluated.",
	},
}

type setAction struct {
	Values []setValue `json:"values" doc:"Values to name, in order; the value of an entry may use the values above it, e.g. values.from" schema:"required"`
}

type setValue struct {
	Name        string `json:"name" doc:"Name of the value, read as results.<id>.output.<name> (letters, digits and _)" schema:"required,example=from"`
	Type        string `json:"type" doc:"Type the value is converted to" schema:"enum=string|int|decimal|float|bool|date|datetime|json,default=string"`
	Description string `json:"description" doc:"What the value means"`
	Value       string `json:"value" doc:"The value: text with ${…} and {{ … }}, evaluated once; may use the values above, e.g. {{ addDays(values.from, 30) }}" schema:"required,example={{ today() }},expressions"`
}

// maxShown is how much of a value an error message shows.
const maxShown = 60

func newSet(with map[string]any) (action.Action, error) {
	a := &setAction{}
	if err := action.DecodeConfig(valuesAsText(with), a); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for i, v := range a.Values {
		switch {
		case !vars.ValidName(v.Name):
			return nil, fmt.Errorf("values[%d]: invalid value name %q (letters, digits and _, not starting with a digit)", i, v.Name)
		case seen[v.Name]:
			return nil, fmt.Errorf("values[%d]: duplicate value %q", i, v.Name)
		case !model.ValueType(v.Type).Valid():
			return nil, fmt.Errorf("values[%d]: invalid type %q for value %q", i, v.Type, v.Name)
		}
		seen[v.Name] = true
	}
	return a, nil
}

// valuesAsText writes a number or true/false given as value of an entry (value: 30) as
// text, as for other fields of text.
func valuesAsText(with map[string]any) map[string]any {
	list, ok := with["values"].([]any)
	if !ok {
		return with
	}
	out := maps.Clone(with)
	items := make([]any, len(list))
	for i, item := range list {
		m, ok := item.(map[string]any)
		if v, has := m["value"]; ok && has && v != nil {
			if _, isText := v.(string); !isText {
				m = maps.Clone(m)
				m["value"] = expr.Format(v)
			}
		}
		items[i] = m
		if !ok {
			items[i] = item
		}
	}
	out["values"] = items
	return out
}

func (a *setAction) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	if err := ctx.Err(); err != nil {
		return action.Result{}, err
	}
	if ec.Eval == nil {
		return action.Result{}, errors.New("evaluating values is not available here")
	}
	values := make(map[string]any, len(a.Values))
	extra := map[string]any{expr.ValuesRoot: values}
	names := make([]string, len(a.Values))
	for i, v := range a.Values {
		x, err := ec.Eval(ctx, v.Value, extra)
		if err != nil {
			if ctx.Err() != nil {
				return action.Result{}, ctx.Err()
			}
			return action.Result{}, fmt.Errorf("value %q: %w", v.Name, err)
		}
		if values[v.Name], err = convertValue(model.ValueType(v.Type), x); err != nil {
			return action.Result{}, valueError(v.Name, model.ValueType(v.Type), x, err)
		}
		names[i] = v.Name
	}
	ec.Logf(slog.LevelDebug, "set %s", strings.Join(names, ", "))
	return action.Result{Output: maps.Clone(values)}, nil
}

// convertValue converts the result of a value to its type by the rules of parameters
// (model.ValueType.Parse); a date or time keeps its point in time, a date becomes the
// start of its day in local time, as for parameters, so that it works with addDays()
// and formatDate().
func convertValue(t model.ValueType, v any) (any, error) {
	switch x := v.(type) {
	case time.Time:
		switch t {
		case model.TypeDate:
			return record.DateOf(x.In(time.Local)).In(time.Local), nil
		case model.TypeDateTime:
			return x, nil
		}
	case record.Date:
		if t == model.TypeDate || t == model.TypeDateTime {
			return x.In(time.Local), nil
		}
	}
	if _, isText := v.(string); t == model.TypeJSON && !isText {
		return record.Normalize(v)
	}
	out, err := t.Parse(expr.Format(v))
	if d, ok := out.(record.Date); ok && err == nil {
		return d.In(time.Local), nil
	}
	return out, err
}

// valueError names the value that cannot be converted; a long value is shortened.
func valueError(name string, t model.ValueType, v any, err error) error {
	text := expr.Format(v)
	if utf8.RuneCountInString(text) <= maxShown {
		return fmt.Errorf("value %q: %w", name, err)
	}
	return fmt.Errorf("value %q: %q… is not a value of type %s", name, string([]rune(text)[:maxShown]), t.OrString())
}
