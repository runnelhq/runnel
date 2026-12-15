package stepdata

import (
	"maps"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/engine/workflow"
)

// ExprContext is the context of an expression in a field, built from the data of the
// last run started in the editor (E25a): what the engine saw when it evaluated the field.
// Secrets are masked like in the data of the steps.
type ExprContext struct {
	// Values are the names of expressions: vars, params, run, results (only of the steps
	// that had ended before), result, action (in an action), row (with forEach), env
	// (empty) and request (nil).
	Values map[string]any
	// Vars are the variables of the run as text, for ${…}.
	Vars map[string]string
	// ForEach tells that the action has forEach, so that expressions may use row.
	ForEach bool
	// NotRun is set when the step did not run: results then holds all steps that ran.
	NotRun bool
	// Truncated are the places where the data was cut (Part is the name, Path the whole
	// path, e.g. results.fetch.output.items); Dropped the steps whose data was not kept.
	Truncated []Truncation
	Dropped   []string
}

// ExprField names the field of an expression in a workflow: a link (Link from 0; -1:
// none) or an action, with its execution (Run from 1; 0: the last) and the entry of
// forEach (Entry from 1; 0: the first).
type ExprField struct {
	Action     string
	Link       int
	Run, Entry int
}

// ExprContext returns the context of an expression in a field (E25a). ErrNoStep: no
// such field, execution or entry.
func (r *Recorder) ExprContext(f ExprField) (ExprContext, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := ExprContext{Values: map[string]any{"env": map[string]any{}, "request": nil, "trigger": nil, "result": nil}, Vars: map[string]string{}}
	var cutoff int
	var err error
	if f.Link >= 0 {
		cutoff, err = r.linkContext(&c, f)
	} else {
		cutoff, err = r.actionContext(&c, f)
	}
	if err != nil {
		return ExprContext{}, err
	}
	r.runContext(&c, cutoff)
	return c, nil
}

// linkContext fills the context of the condition of a link: it sees the results up to its
// source, which is result. It returns the cutoff of the results.
func (r *Recorder) linkContext(c *ExprContext, f ExprField) (int, error) {
	if f.Link >= len(r.links) {
		return 0, ErrNoStep
	}
	e, err := pick(r.execs[r.links[f.Link].link.From], f.Run)
	if err != nil {
		return 0, err
	}
	if e == nil || e.end == 0 {
		c.NotRun = true
		return r.seq + 1, nil // all steps that have ended
	}
	c.Values["result"] = r.result(c, e)
	return e.end + 1, nil
}

// actionContext fills the context of a field of an action, taken when the action started,
// with row for forEach. It returns the cutoff of the results.
func (r *Recorder) actionContext(c *ExprContext, f ExprField) (int, error) {
	a, ok := r.actions[f.Action]
	if !ok {
		return 0, ErrNoStep
	}
	forEach := a.ForEach != ""
	c.Values["action"] = map[string]any{"id": a.ID, "type": a.Type}
	if !forEach && f.Entry > 0 {
		return 0, ErrNoStep
	}
	c.ForEach = forEach
	e, err := pick(r.execs[f.Action], f.Run)
	if err != nil {
		return 0, err
	}
	cutoff := r.seq + 1 // without an execution: all steps that have ended
	if e == nil || e.status == workflow.Skipped {
		c.NotRun = true
	} else {
		cutoff = e.begin
		if e.by >= 0 {
			if src := r.latest(r.links[e.by].link.From, cutoff); src != nil {
				c.Values["result"] = r.result(c, src)
			}
		}
	}
	if !forEach {
		return cutoff, nil
	}
	c.Values["row"] = nil
	if e != nil && len(e.entries) > 0 {
		entry := max(f.Entry, 1)
		if entry > len(e.entries) {
			return 0, ErrNoStep
		}
		io := e.entries[entry-1].io
		c.Values["row"] = io.Row
		c.cut(io.Truncated, "row", "row")
	}
	return cutoff, nil
}

// runContext fills results (the steps that ended before cutoff), vars, params and run.
func (r *Recorder) runContext(c *ExprContext, cutoff int) {
	results := map[string]any{}
	for _, id := range r.order {
		if e := r.latest(id, cutoff); e != nil {
			results[id] = r.result(c, e)
		}
	}
	c.Values["results"] = results
	for _, name := range []string{"vars", "params"} {
		v := r.start[name]
		if v == nil {
			v = map[string]any{}
		}
		c.Values[name] = v
	}
	run := maps.Clone(r.start["run"])
	if run == nil {
		run = map[string]any{}
	}
	run["lastError"] = r.lastError(cutoff)
	c.Values["run"] = run
	for k, v := range r.start["vars"] {
		if s, ok := v.(string); ok {
			c.Vars[k] = s
		}
	}
	for _, t := range r.cuts {
		c.cut([]Truncation{t}, t.Part, t.Part)
	}
}

// pick returns execution n (from 1; 0: the last) of execs; nil if there is none.
func pick(execs []*stepExec, n int) (*stepExec, error) {
	switch {
	case n == 0 && len(execs) == 0:
		return nil, nil
	case n == 0:
		return execs[len(execs)-1], nil
	case n > len(execs):
		return nil, ErrNoStep
	}
	return execs[n-1], nil
}

// latest returns the last execution of an action that ended before cutoff; nil if none.
func (r *Recorder) latest(id string, cutoff int) *stepExec {
	var found *stepExec
	for _, e := range r.execs[id] {
		if e.end > 0 && e.end < cutoff {
			found = e
		}
	}
	return found
}

// lastError is run.lastError as the engine had it before cutoff.
func (r *Recorder) lastError(cutoff int) string {
	last, msg := 0, ""
	for _, execs := range r.execs {
		for _, e := range execs {
			if e.failure != "" && e.end > last && e.end < cutoff {
				last, msg = e.end, e.failure
			}
		}
	}
	return msg
}

// result is the result of an execution as the engine keeps it in results (r.mu held).
func (r *Recorder) result(c *ExprContext, e *stepExec) map[string]any {
	c.cut(e.io.Truncated, "results", keyPath("results", e.a.ID))
	if e.io.Dropped && !slices.Contains(c.Dropped, e.a.ID) {
		c.Dropped = append(c.Dropped, e.a.ID)
	}
	return map[string]any{"id": e.a.ID, "type": e.a.Type, "status": string(e.status), "success": e.status == workflow.Succeeded,
		"output": e.io.Output, "durationMs": e.duration.Milliseconds(), "error": e.failure}
}

// cut adds the places where data was cut, below the path base.
func (c *ExprContext) cut(cuts []Truncation, name, base string) {
	for _, t := range cuts {
		if t.Part == "input" {
			continue // results hold the output only
		}
		path := base
		if t.Part == "output" {
			path += ".output"
		}
		switch {
		case t.Path == "":
		case strings.HasPrefix(t.Path, "["):
			path += t.Path
		default:
			path += "." + t.Path
		}
		if slices.ContainsFunc(c.Truncated, func(x Truncation) bool { return x.Path == path }) {
			continue
		}
		t.Part, t.Path = name, path
		c.Truncated = append(c.Truncated, t)
	}
}
