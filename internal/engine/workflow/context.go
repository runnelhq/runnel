package workflow

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/schema"
	"github.com/runnelhq/runnel/internal/vars"
)

// runContext holds what expressions can use during a run (ADR 0006): vars, params,
// env, run and the results of the actions so far. It belongs to the scheduler's goroutine.
type runContext struct {
	// scope resolves ${…} references; nil if the runner has none (texts stay as they are).
	scope   *vars.Scope
	vars    map[string]any
	params  map[string]any
	env     map[string]any
	run     map[string]any
	results map[string]any
	// request is the request of the caller of an http trigger; nil (untyped) otherwise,
	// so that request == nil holds in expressions.
	request any
	// trigger is trigger in expressions (Options.Trigger); nil (untyped) without one.
	trigger any
	// with holds the fields of the call of a composite action (Options.Call).
	with map[string]any
}

// newRunContext evaluates expressions in parameter defaults and prepares the context.
func (r *Runner) newRunContext(ctx context.Context, runID string, started time.Time) (*runContext, error) {
	// Without a scope, vars and params come from the parameter defaults alone.
	scope := r.opts.Scope
	if scope == nil {
		scope = model.Scope(r.w, nil, nil, nil, nil)
	}
	c := &runContext{
		env: model.Environ(),
		run: map[string]any{
			"id": runID, "workflow": r.w.Name, "environment": r.opts.Environment,
			"startedAt": started, "lastError": "",
		},
		results: map[string]any{},
		request: requestValue(r.opts.Request),
		trigger: requestValue(r.opts.Trigger),
	}
	if call := r.opts.Call; call != nil {
		// A composite action sees only its fields and the outer run (ADR 0034).
		c.env, c.with = nil, call.With
		if c.with == nil {
			c.with = map[string]any{}
		}
		c.run = maps.Clone(call.Run)
		if c.run == nil {
			c.run = map[string]any{}
		}
		c.run["lastError"] = ""
	}

	// Defaults of parameters that were not given may be expressions; they are evaluated
	// once, in the order of declaration, and replace the text in the variables.
	defaults := map[string]string{}
	computed := false
	for _, p := range r.w.Parameters {
		defaults[p.Name] = p.Default
		_, layer, _ := scope.Lookup(p.Name)
		if layer != model.ParameterDefaultsLayer || !expr.Contains(p.Default) {
			continue
		}
		c.fill(scope.ReplaceLayer(model.ParameterDefaultsLayer, defaults), r.w.Parameters)
		v, err := r.evalText(ctx, p.Default, r.expandWith(scope), c.values(nil))
		if err != nil {
			return nil, fmt.Errorf("parameter %q: default value: %w", p.Name, err)
		}
		defaults[p.Name] = expr.Format(v)
		computed = true
	}
	if computed {
		scope = scope.ReplaceLayer(model.ParameterDefaultsLayer, defaults)
	}
	c.fill(scope, r.w.Parameters)
	c.scope = r.expandWith(scope)
	return c, nil
}

// expandWith returns the scope for resolving ${…} references: nil if the runner has none.
func (r *Runner) expandWith(scope *vars.Scope) *vars.Scope {
	if r.opts.Scope == nil {
		return nil
	}
	return scope
}

// fill sets vars (all variables, resolved) and params (declared parameters with their type).
func (c *runContext) fill(scope *vars.Scope, params []model.Parameter) {
	c.vars, c.params = model.ExprValues(scope, params)
}

// values returns the context for one evaluation; result is the result of the action
// the expression refers to (nil if none). Maps are copied, so that an action running
// in its own goroutine is not affected by later results.
func (c *runContext) values(result any) map[string]any {
	if c.with != nil {
		return map[string]any{
			"with":    c.with,
			"run":     maps.Clone(c.run),
			"results": maps.Clone(c.results),
			"result":  result,
		}
	}
	return map[string]any{
		"vars":    c.vars,
		"params":  c.params,
		"env":     c.env,
		"run":     maps.Clone(c.run),
		"results": maps.Clone(c.results),
		"result":  result,
		"request": c.request,
		"trigger": c.trigger,
	}
}

// record stores the result of an action for the following expressions.
func (c *runContext) record(a *model.Action, status Status, res action.Result, err error, d time.Duration) map[string]any {
	v := map[string]any{
		"id": a.ID, "type": a.Type, "status": string(status), "success": status == Succeeded,
		"output": res.Output, "durationMs": d.Milliseconds(), "error": "",
	}
	if err != nil {
		v["error"] = err.Error()
		c.run["lastError"] = err.Error()
	}
	c.results[a.ID] = v
	return v
}

// template returns the compiled template of a text; templates are compiled once per runner.
func (r *Runner) template(text string) (*expr.Template, error) {
	if t, ok := r.templates.Load(text); ok {
		return t.(*expr.Template), nil
	}
	_, roots := r.opts.roots()
	// row, connection and values are checked when the file is read (S24b, S95, S133a).
	t, err := expr.Compile(text, append(slices.Clone(roots), expr.ConnectionRoot, expr.ValuesRoot))
	if err != nil {
		return nil, err
	}
	r.templates.Store(text, t)
	return t, nil
}

// evalText resolves ${…} references and then evaluates {{ … }} expressions (ADR 0006).
// A text that is one expression keeps the type of its result. Values given at start stay
// text (K22, vars.Scope.ExpandTemplate).
func (r *Runner) evalText(ctx context.Context, text string, scope *vars.Scope, values map[string]any) (any, error) {
	if scope != nil {
		var err error
		if text, err = scope.ExpandTemplate(text); err != nil {
			return nil, err
		}
	}
	if !expr.Contains(text) {
		return text, nil
	}
	t, err := r.template(text)
	if err != nil {
		return nil, err
	}
	return t.Eval(ctx, values)
}

// condition evaluates the expression condition of a link; the result must be true or
// false. It also returns the text after ${…} and its template (nil if there is none).
func (r *Runner) condition(ctx context.Context, when string, scope *vars.Scope, values map[string]any) (bool, string, *expr.Template, error) {
	if scope != nil {
		expanded, err := scope.ExpandTemplate(when)
		if err != nil {
			return false, when, nil, err
		}
		when = expanded
	}
	t, err := r.template(when)
	if err != nil {
		return false, when, nil, err
	}
	ok, err := t.EvalBool(ctx, values)
	return ok, when, t, err
}

// evalWith resolves variables and expressions in an action's configuration. A field
// that is text in the schema of the action gets the result as text.
// asText writes numbers and true/false as text where the schema of the action expects
// text, e.g. "status: 404" for a field that may also hold "{{ … }}" – as when the action
// runs (evalWith) and like the pipeline engine, so that the check before a run agrees.
func asText(with map[string]any, reg *action.Registry, typ string) map[string]any {
	d, ok := reg.Descriptor(typ)
	if !ok || d.Schema == nil || with == nil {
		return with
	}
	out := maps.Clone(with)
	for _, p := range d.Schema.Properties {
		switch v := out[p.Name].(type) {
		case string, nil, map[string]any, []any:
		default:
			if p.Schema.Type == "string" {
				out[p.Name] = expr.Format(v)
			}
		}
	}
	return out
}

// withKinds are the kinds of the fields of an action that its schema gives.
type withKinds struct {
	text, secret, literal, program, params map[string]bool
	// deferred are the fields with texts the action evaluates itself (option expressions,
	// e.g. with.values of core.set, S133a): passed as written, evaluated with
	// ExecContext.Eval; nil for most types.
	deferred map[string]bool
}

// fill sets the kinds of the fields of an action of type typ; the maps are made by the
// caller, so that they can stay on its stack.
func (k *withKinds) fill(r *Runner, typ string) {
	if d, ok := r.opts.Registry.Descriptor(typ); ok && d.Schema != nil {
		for _, p := range d.Schema.Properties {
			k.text[p.Name] = p.Schema.Type == "string"
			k.secret[p.Name] = p.Schema.Format == schema.FormatSecret
			k.literal[p.Name] = p.Schema.Format == schema.FormatSQL || p.Schema.Format == schema.FormatScript
			k.program[p.Name] = p.Schema.Format == schema.FormatProgram
			k.params[p.Name] = p.Schema.Format == schema.FormatParams
		}
		k.deferred = r.deferredFields(typ, d.Schema)
	}
}

// deferredFields returns the top-level fields of an action type that hold texts marked
// with the option expressions; found once per type and runner.
func (r *Runner) deferredFields(typ string, s *schema.Schema) map[string]bool {
	if m, ok := r.deferred.Load(typ); ok {
		return m.(map[string]bool)
	}
	var m map[string]bool
	for _, p := range s.ExpressionPaths() {
		if m == nil {
			m = map[string]bool{}
		}
		m[p[0]] = true
	}
	r.deferred.Store(typ, m)
	return m
}

func (r *Runner) evalWith(ctx context.Context, a *model.Action, scope *vars.Scope, values map[string]any) (map[string]any, error) {
	if a.With == nil {
		return nil, nil
	}
	kinds := withKinds{map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, nil}
	kinds.fill(r, a.Type)
	out := make(map[string]any, len(a.With))
	values, err := r.connectionValues(ctx, a, &kinds, scope, values, out)
	if err != nil {
		return nil, err
	}
	for k, v := range a.With {
		if _, done := out[k]; done {
			continue
		}
		if kinds.deferred[k] {
			out[k] = v
			continue
		}
		e, err := r.evalField(ctx, &kinds, k, v, scope, values)
		if err != nil {
			return nil, err
		}
		out[k] = e
	}
	return out, nil
}

// connectionValues adds the root connection to values for the other fields of an action
// that uses it (S95): with.connection is evaluated first (into out), the connection
// resolved and its values asked from the action type.
func (r *Runner) connectionValues(ctx context.Context, a *model.Action, kinds *withKinds, scope *vars.Scope, values, out map[string]any) (map[string]any, error) {
	def, ok := r.opts.Registry.Lookup(a.Type)
	if !ok || def.ConnectionValues == nil {
		return values, nil
	}
	rest := maps.Clone(a.With)
	delete(rest, "connection")
	names, other := expr.RootUse(rest, expr.ConnectionRoot)
	if len(names) == 0 && !other {
		return values, nil
	}
	field, err := r.evalField(ctx, kinds, "connection", a.With["connection"], scope, values)
	if err != nil {
		return nil, err
	}
	out["connection"] = field
	name, _ := field.(string)
	if name == "" || r.opts.Connections == nil {
		return nil, errors.New("connection: expressions with connection need a connection under with.connection")
	}
	conn, err := r.opts.Connections(ctx, name)
	if err != nil {
		return nil, err
	}
	v, err := def.ConnectionValues(ctx, conn, func(n string) bool { return other || slices.Contains(names, n) })
	if err != nil {
		return nil, err
	}
	values = maps.Clone(values)
	values[expr.ConnectionRoot] = v
	return values, nil
}

// evalField evaluates the field k of with by its kind; errors name the field.
func (r *Runner) evalField(ctx context.Context, kinds *withKinds, k string, v any, scope *vars.Scope, values map[string]any) (any, error) {
	if kinds.literal[k] {
		// SQL and scripts as written: values come as parameters (ADR 0022, 0023).
		return v, nil
	}
	s, isString := v.(string)
	m, isMap := v.(map[string]any)
	var e any
	var err error
	switch {
	case isString && kinds.program[k]:
		// The program of shell.run: variables only, no expressions (ADR 0023).
		e, err = expandText(s, scope)
	case isMap && kinds.secret[k]:
		// A mapping of secrets, e.g. env of shell.run: each value like a field for a secret.
		return evalMap(k, m, func(x any) (any, error) {
			if s, isText := x.(string); isText {
				return r.secret(s, scope)
			}
			return x, nil
		})
	case isMap && kinds.params[k]:
		// Values for a script (ADR 0028): one with ${secret:…} like a field for a
		// secret (no expressions), the others like any value.
		return evalMap(k, m, func(x any) (any, error) {
			if s, isText := x.(string); isText && strings.Contains(s, "${secret:") {
				return expandSecret(s, scope)
			}
			return r.evalValue(ctx, x, scope, values)
		})
	case isString && kinds.secret[k]:
		// A secret (ADR 0022): ${…} only, no expressions, so that the value never
		// becomes the source of an expression or part of its error messages.
		e, err = r.secret(s, scope)
	default:
		e, err = r.evalValue(ctx, v, scope, values)
		if _, isText := e.(string); err == nil && kinds.text[k] && !isText && e != nil {
			e = expr.Format(e)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", k, err)
	}
	return e, nil
}

// evalMap evaluates each value of the mapping m of the field k with one.
func evalMap(k string, m map[string]any, one func(any) (any, error)) (map[string]any, error) {
	e := make(map[string]any, len(m))
	for name, x := range m {
		v, err := one(x)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", k, name, err)
		}
		e[name] = v
	}
	return e, nil
}

func (r *Runner) evalValue(ctx context.Context, v any, scope *vars.Scope, values map[string]any) (any, error) {
	switch v := v.(type) {
	case string:
		return r.evalText(ctx, v, scope, values)
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			x, err := r.evalValue(ctx, e, scope, values)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", k, err)
			}
			out[k] = x
		}
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			x, err := r.evalValue(ctx, e, scope, values)
			if err != nil {
				return nil, fmt.Errorf("[%d]: %w", i, err)
			}
			out[i] = x
		}
		return out, nil
	}
	return v, nil
}

// requestValue returns r, or an untyped nil for a nil map, so that == nil holds in
// expressions (request, trigger).
func requestValue(r map[string]any) any {
	if r == nil {
		return nil
	}
	return r
}

// expandText resolves the variables of a text without expressions; without a scope it
// stays as it is.
func expandText(text string, scope *vars.Scope) (string, error) {
	if scope == nil {
		return text, nil
	}
	return scope.Expand(text)
}

// secret resolves a field for a secret: ${…}, or in a composite action a field of the
// call of format secret as it is, {{ with.<name> }} (ADR 0034, checked when the file
// is read); a field that was not given is empty.
func (r *Runner) secret(text string, scope *vars.Scope) (string, error) {
	if call := r.opts.Call; call != nil && expr.Contains(text) {
		t, err := r.template(text)
		if err != nil {
			return "", err
		}
		name, ok := t.Member("with")
		if !ok {
			return "", errors.New("a field for a secret takes a field of format secret as it is, e.g. {{ with.password }}")
		}
		return call.Secrets[name], nil
	}
	return expandSecret(text, scope)
}

// expandSecret resolves a field for a secret; without a scope it stays as it is.
func expandSecret(text string, scope *vars.Scope) (string, error) {
	if scope == nil {
		return text, nil
	}
	return scope.ExpandSecret(text)
}
