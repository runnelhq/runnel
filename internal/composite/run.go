package composite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/paths"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/schema"
)

// MaxDepth is how deeply composite actions may call each other in a run (ADR 0034).
const MaxDepth = 10

// Definition returns the action type typ of the composite action c: its content runs in
// the run of the calling action, with the action types of reg (which returns the
// registry of the run, that also holds the composite actions, for nesting).
func Definition(c *model.CompositeAction, typ string, reg func() *action.Registry) action.Definition {
	d := Descriptor(c, typ)
	return action.Definition{
		Type: typ, Category: d.Category, Label: d.Label, Description: d.Description,
		Example: d.Example, Schema: d.Schema, Reference: d.Reference, Internal: d.Internal,
		New: func(with map[string]any) (action.Action, error) {
			if err := schema.CheckConfig(d.Schema, with); err != nil {
				return nil, err
			}
			return &call{c: c, typ: typ, with: with, reg: reg}, nil
		},
	}
}

// withCodeDir returns the definition d of a composite action of a plugin: the code files
// of its content (file of core.script and shell.powershell, require) are resolved
// against dir, the folder of the plugin (ADR 0034).
func withCodeDir(d action.Definition, dir string) action.Definition {
	create := d.New
	d.New = func(with map[string]any) (action.Action, error) {
		a, err := create(with)
		if c, ok := a.(*call); ok {
			c.codeDir = dir
		}
		return a, err
	}
	return d
}

// call is one use of a composite action with its configuration.
type call struct {
	c       *model.CompositeAction
	typ     string
	with    map[string]any
	reg     func() *action.Registry
	codeDir string // folder of the plugin; "" in the project
}

type depthKey struct{}

// Execute runs the content with the fields of the call; every execution has its own state.
func (a *call) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	chain, _ := ctx.Value(depthKey{}).([]string)
	if len(chain) >= MaxDepth {
		return action.Result{}, fmt.Errorf("composite actions are nested more than %d deep: %s", MaxDepth,
			strings.Join(append(slices.Clone(chain), a.typ), " → "))
	}
	ctx = context.WithValue(ctx, depthKey{}, append(slices.Clone(chain), a.typ))
	ctx = paths.WithCodeBase(ctx, a.codeDir)

	with, secrets, err := fieldValues(a.c, a.with)
	if err != nil {
		return action.Result{}, err
	}
	outputs := make(map[string]string, len(a.c.Outputs))
	for n, o := range a.c.Outputs {
		outputs[n] = o.Value
	}
	reg := a.reg()
	steps, ctx := workflow.CallSteps(ctx, a.c.Content, reg) // in a run of the editor (E44b4a)
	st := ec.State.Call()                                   // its changes count if the action succeeds
	r, err := workflow.Prepare(a.c.Content, workflow.Options{
		Registry:    reg,
		Steps:       steps,
		RunID:       ec.RunID,
		Observer:    logTo(ec),
		Connections: ec.Connection,
		Plugins:     keepOpen(ec.Plugins),
		Workflows:   workflows(ec),
		Pipelines:   pipelines(ec),
		State:       st,
		Call:        &workflow.Call{With: with, Secrets: secrets, Run: ec.Run, Outputs: outputs},
	})
	if err != nil {
		return action.Result{}, fmt.Errorf("%s cannot run: %w", a.typ, err)
	}
	res := r.Run(ctx)
	switch {
	case res.Status == workflow.Succeeded:
		out, err := outputValues(a.c, res.Outputs)
		if err == nil {
			st.Done()
		}
		return action.Result{Output: out}, err
	case ctx.Err() != nil:
		return action.Result{}, ctx.Err()
	case res.Err != nil:
		return action.Result{}, res.Err
	}
	return action.Result{}, fmt.Errorf("%s ended as %s", a.typ, res.Status)
}

// logTo passes the log of the inner actions to the log of the calling action, each
// message starting with the id of the inner action, e.g. "upload: 3 files sent"; the
// start and end of each inner action as debug.
func logTo(ec *action.ExecContext) func(workflow.Event) {
	if ec.Log == nil {
		return nil
	}
	return func(e workflow.Event) {
		level, msg := e.Level, e.Message
		switch e.Kind {
		case workflow.Log:
		case workflow.ActionStarted:
			level, msg = slog.LevelDebug, "started ("+e.ActionType+")"
		case workflow.ActionFinished:
			level, msg = slog.LevelDebug, fmt.Sprintf("%s in %s", e.Status, e.Duration.Round(time.Millisecond))
		default:
			return
		}
		if e.ActionID != "" {
			msg = e.ActionID + ": " + msg
		}
		ec.Log(level, msg)
	}
}

// openPlugins runs actions of plugins in the processes of the outer run, which are
// closed when that run ends, not when the content of a composite action does.
type openPlugins struct{ action.PluginRunner }

func (openPlugins) Close() {}

func keepOpen(p action.PluginRunner) action.PluginRunner {
	if p == nil {
		return nil
	}
	return openPlugins{p}
}

func workflows(ec *action.ExecContext) action.WorkflowRunner {
	if ec.RunWorkflow == nil {
		return nil
	}
	return func(ctx context.Context, c action.WorkflowCall) (map[string]any, error) {
		return ec.RunWorkflow(ctx, c.Name, c.Params)
	}
}

func pipelines(ec *action.ExecContext) action.PipelineRunner {
	if ec.RunPipeline == nil {
		return nil
	}
	return func(ctx context.Context, c action.PipelineCall) (map[string]any, error) {
		return ec.RunPipeline(ctx, c.Name, c.Params, c.Rows)
	}
}

// fieldValues returns the values of the fields of the call with their types and
// defaults, and apart from them the values of the fields of format secret.
func fieldValues(c *model.CompositeAction, given map[string]any) (map[string]any, map[string]string, error) {
	with := make(map[string]any, len(c.FieldNames))
	secrets := map[string]string{}
	for _, n := range c.FieldNames {
		f := c.With[n]
		v, ok := given[n]
		if !ok || v == nil {
			v = f.Default
		}
		if f.Format == "secret" {
			if v != nil {
				secrets[n] = expr.Format(v)
			}
			continue
		}
		if v == nil {
			with[n] = nil
			continue
		}
		typed, err := convert(f.Type, v)
		if err != nil {
			return nil, nil, fmt.Errorf("field %q: %w", n, err)
		}
		if len(f.Enum) > 0 && !slices.ContainsFunc(f.Enum, func(e any) bool { return equal(e, typed) }) {
			return nil, nil, fmt.Errorf("field %q: %s is not one of the allowed values", n, expr.Format(typed))
		}
		with[n] = typed
	}
	return with, secrets, nil
}

// outputValues checks the outputs against their types; numbers and true/false given as
// text are converted, and a text output gets other values as text.
func outputValues(c *model.CompositeAction, values map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(values))
	for _, n := range c.OutputNames {
		v, err := convert(c.Outputs[n].Type, values[n])
		if err != nil {
			return nil, fmt.Errorf("output %q: %w", n, err)
		}
		out[n] = v
	}
	return out, nil
}

// convert returns v as a value of the field or output type typ (empty: string for
// fields; see FieldTypes and OutputTypes).
func convert(typ string, v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	switch typ {
	case "", "string":
		if s, ok := v.(string); ok {
			return s, nil
		}
		return expr.Format(v), nil
	case "integer":
		return toInt(v)
	case "number":
		return toNumber(v)
	case "boolean":
		return toBool(v)
	case "datetime":
		if _, ok := v.(time.Time); ok {
			return v, nil
		}
	case "list":
		if _, ok := v.([]any); ok {
			return v, nil
		}
	case "object":
		if _, ok := v.(map[string]any); ok {
			return v, nil
		}
	case "any":
		return v, nil
	}
	return nil, fmt.Errorf("%s is not of type %s", expr.Format(v), typ)
}

func toInt(v any) (any, error) {
	// Exact values first: a float64 has only 53 bits.
	text := ""
	switch x := v.(type) {
	case int:
		return int64(x), nil
	case int64:
		return x, nil
	case decimal.Decimal:
		if x.IsInteger() && x.BigInt().IsInt64() {
			return x.BigInt().Int64(), nil
		}
		return nil, fmt.Errorf("%s is not of type integer", expr.Format(v))
	case json.Number:
		text = x.String()
	case string:
		text = strings.TrimSpace(x)
	}
	if n, err := strconv.ParseInt(text, 10, 64); err == nil {
		return n, nil
	}
	f, err := toNumber(v)
	if err != nil {
		return nil, errors.New(strings.Replace(err.Error(), "type number", "type integer", 1))
	}
	n := f.(float64)
	if n != math.Trunc(n) || math.Abs(n) > 1<<53 {
		return nil, fmt.Errorf("%s is not of type integer", expr.Format(v))
	}
	return int64(n), nil
}

func toNumber(v any) (any, error) {
	switch x := v.(type) {
	case int:
		return float64(x), nil
	case int64:
		return float64(x), nil
	case uint64:
		return float64(x), nil
	case float64, decimal.Decimal: // a decimal stays exact
		return x, nil
	case json.Number:
		return x.Float64()
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
			return f, nil
		}
	}
	return nil, fmt.Errorf("%s is not of type number", expr.Format(v))
}

func toBool(v any) (any, error) {
	switch x := v.(type) {
	case bool:
		return x, nil
	case string:
		if b, err := strconv.ParseBool(strings.TrimSpace(x)); err == nil {
			return b, nil
		}
	}
	return nil, fmt.Errorf("%s is not of type boolean", expr.Format(v))
}

// equal compares a value of enum (as written in the file) with a converted value.
func equal(e, v any) bool {
	x, err := convert(typeOf(v), e)
	if err != nil {
		return false
	}
	if d, ok := v.(decimal.Decimal); ok {
		y, ok := record.ToDecimal(x)
		return ok && y.Equal(d)
	}
	return x == v
}

func typeOf(v any) string {
	switch v.(type) {
	case int64:
		return "integer"
	case float64, decimal.Decimal:
		return "number"
	case bool:
		return "boolean"
	}
	return "string"
}
