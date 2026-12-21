package core

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// Executors (ADR 0021, section 4): core.pipeline-executor and core.workflow-executor run
// a pipeline or workflow once per record or group. They share the parameters per run,
// the groups and the outputs: results gets a record per run, main (the data links not
// named by an output) the records once their run has succeeded, the error link those of
// a run that failed.

// executorGroups are the configuration fields for groups of records.
type executorGroups struct {
	// GroupSize is text, so that it can be a variable (${SIZE}).
	GroupBy    string `json:"groupBy" doc:"none: a run per record; size: a run per groupSize records; field: a run per records in a row with the same value of groupField" schema:"enum=none|size|field,default=none"`
	GroupSize  string `json:"groupSize" doc:"Records per run with groupBy: size, e.g. 100 or ${SIZE}" schema:"example=100"`
	GroupField string `json:"groupField" doc:"Field whose value forms the groups with groupBy: field; sort by it first, as only records in a row form a group" schema:"format=runnel-field,example=kdnr"`
}

// maxGroup is the most records a group holds in memory until its run ends.
const maxGroup = 100_000

// executor is the part of an executor transform that does not depend on what it runs.
type executor struct {
	executorGroups
	// kind ("pipeline" or "workflow") and name of what runs, for messages.
	kind, name string
	// results names the target of the records per run; empty: none.
	results string
	names   []string // of the parameters, in order
	fixed   map[string]string
	exprs   map[string]*transform.Expression
	// size is the most records of a group: 1 without groupBy, groupSize with size.
	size int
	// extra are the fields of the record per run after status, e.g. rows.
	extra []record.Field
	// result is the schema of the records for results.
	result record.Schema
	// main are the targets of the records after their run.
	main []string
}

// executorRun runs what the executor runs once, for a group with the parameters of the
// run; it returns the run id (empty if it did not start) and the values of the extra
// fields of the record for results.
type executorRun func(ctx context.Context, out *transform.Output, group []record.Record, params map[string]string) (string, []any, error)

// newExecutor compiles the parameters and checks the groups; extra are the fields of the
// record per run after status, with their types.
func newExecutor(kind, name string, params map[string]any, results string, g executorGroups, extra ...record.Field) (executor, error) {
	e := executor{executorGroups: g, kind: kind, name: name, results: results, extra: extra,
		names: slices.Sorted(maps.Keys(params)), fixed: map[string]string{}, exprs: map[string]*transform.Expression{}}
	// Parameters are text, like on the command line; what runs converts them.
	for name, v := range params {
		text := expr.Format(v)
		if !expr.Contains(text) {
			e.fixed[name] = text
			continue
		}
		x, err := transform.CompileExpression(text)
		if err != nil {
			return e, &transform.FieldError{Field: "params." + name, Err: err}
		}
		e.exprs[name] = x
	}
	if err := e.parseGroups(); err != nil {
		return e, err
	}
	// The record per run for results: its fields, then the parameters as text.
	e.result = record.Schema{}.With("runId", record.String).With("status", record.String)
	for _, f := range extra {
		e.result = e.result.With(f.Name, f.Value.(record.Type))
	}
	e.result = e.result.With("durationMs", record.Int).With("error", record.String)
	for _, name := range e.names {
		if !e.resultField(name) {
			e.result = e.result.With(name, record.String)
		}
	}
	return e, nil
}

// resultField reports whether name is a field of the record per run before the
// parameters; a parameter of that name is left out.
func (e *executor) resultField(name string) bool {
	switch name {
	case "runId", "status", "durationMs", "error":
		return true
	}
	return slices.ContainsFunc(e.extra, func(f record.Field) bool { return f.Name == name })
}

// parseGroups checks groupBy with groupSize and groupField.
func (e *executor) parseGroups() error {
	e.size = 1
	switch e.GroupBy {
	case "", "none":
	case "size":
		n, ok, err := transform.ParseWholeNumber("groupSize", e.GroupSize)
		if err != nil {
			return err
		}
		// Not ok: ${…} that is resolved only before the run.
		if (!ok && e.GroupSize == "") || (ok && (n < 1 || n > maxGroup)) {
			return fmt.Errorf("groupSize: %q is not a whole number from 1 to %d", e.GroupSize, maxGroup)
		}
		e.size = int(max(n, 1))
	case "field":
		if e.GroupField == "" {
			return errors.New("groupField: groupBy: field needs the field whose value forms the groups")
		}
		e.size = maxGroup
	default:
		return fmt.Errorf("groupBy: %q is not none, size or field", e.GroupBy)
	}
	return nil
}

// later are the parameters whose values come from the records.
func (e *executor) later() []string { return slices.Sorted(maps.Keys(e.exprs)) }

// executorOutput is an output of an executor with the field that names its target.
type executorOutput struct{ field, target string }

// init checks the fields of the records and the groups; outputs are the outputs naming
// targets besides results. The other data links are main.
func (e *executor) init(ic *transform.InitContext, outputs ...executorOutput) {
	for _, name := range e.later() {
		for _, f := range e.exprs[name].Fields() {
			ic.Use(f, "params."+name)
		}
	}
	// A field of another kind of group stays, e.g. after groupBy was changed in the editor.
	if e.GroupSize != "" && e.GroupBy != "size" {
		ic.Warn("groupSize", "groupSize is used only with groupBy: size")
	}
	if e.GroupField != "" && e.GroupBy != "field" {
		ic.Warn("groupField", "groupField is used only with groupBy: field")
	}
	if e.GroupBy == "field" {
		ic.Use(e.GroupField, "groupField")
		if ic.Copies > 1 {
			ic.Warn("groupBy", fmt.Sprintf("each of the %d copies forms its own groups: records with the same value of %s can run in different groups; use copies: 1", ic.Copies, e.GroupField))
		}
	}
	outputs = append(outputs, executorOutput{"results", e.results})
	e.main = slices.DeleteFunc(slices.Clone(ic.Targets), func(id string) bool {
		return slices.ContainsFunc(outputs, func(o executorOutput) bool { return o.target == id })
	})
	for i, o := range outputs {
		if o.target == "" {
			continue
		}
		if !slices.Contains(ic.Targets, o.target) {
			ic.Error(o.field, fmt.Sprintf("no data link leads to %q%s", o.target, model.Suggest(o.target, ic.Targets)))
		}
		for _, other := range outputs[i+1:] {
			if other.target == o.target {
				ic.Error(other.field, fmt.Sprintf("%s and %s both name %q; each output needs a data link of its own", o.field, other.field, o.target))
			}
		}
	}
	if e.results != "" {
		ic.SchemaTo(e.results, e.result)
	}
}

// executorCounts are the runs of a transform.
type executorCounts struct{ runs, failed int64 }

// process forms the groups of the records of in and runs each one with run.
func (e *executor) process(ctx context.Context, in <-chan transform.Batch, out *transform.Output, run executorRun) (executorCounts, error) {
	var n executorCounts
	var group []record.Record
	var key string
	for b := range in {
		for _, r := range b {
			// With groupBy: field, a group ends where the value changes.
			if e.GroupBy == "field" {
				v, _ := r.Get(e.GroupField)
				if k := record.Key(v); len(group) > 0 && k != key {
					if err := e.runFor(ctx, out, group, &n, run); err != nil {
						return n, err
					}
					group = nil
				}
				key = record.Key(v)
				if len(group) == maxGroup {
					return n, fmt.Errorf("more than %d records in a row have the value %s in %s; a group is held in memory until its run ends", maxGroup, expr.Format(v), e.GroupField)
				}
			}
			group = append(group, r)
			if len(group) == e.size && e.GroupBy != "field" {
				if err := e.runFor(ctx, out, group, &n, run); err != nil {
					return n, err
				}
				group = nil
			}
		}
	}
	if len(group) > 0 {
		if err := e.runFor(ctx, out, group, &n, run); err != nil {
			return n, err
		}
	}
	return n, ctx.Err()
}

// runFor runs once for a group of records and passes them on: on the links of main once
// the run succeeded, to the error link when it failed; a record of the run goes to
// results.
func (e *executor) runFor(ctx context.Context, out *transform.Output, group []record.Record, n *executorCounts, run executorRun) error {
	n.runs++
	start := time.Now()
	params, err := e.params(ctx, out, group[0])
	var id string
	var extra []any
	if err == nil {
		id, extra, err = run(ctx, out, group, params)
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if e.results != "" {
		if err := out.EmitTo(e.results, e.resultOf(params, id, extra, err, time.Since(start))); err != nil {
			return err
		}
	}
	if err != nil {
		n.failed++
		what := fmt.Sprintf("record %d", n.runs)
		if e.size > 1 {
			what = fmt.Sprintf("run %d", n.runs)
		}
		for _, r := range group {
			if err := out.Fail(r, "", fmt.Errorf("%s: %w", what, err)); err != nil {
				return err
			}
		}
		return nil
	}
	for _, r := range group {
		for i, target := range e.main {
			rec := r
			if i < len(e.main)-1 {
				rec = r.Clone() // each link gets its own record
			}
			if err := out.EmitTo(target, rec); err != nil {
				return err
			}
		}
	}
	return nil
}

// params are the parameters of a run; first is the first record of its group.
func (e *executor) params(ctx context.Context, out *transform.Output, first record.Record) (map[string]string, error) {
	params := maps.Clone(e.fixed)
	for name, x := range e.exprs {
		v, err := x.Value(ctx, out, first)
		if err != nil {
			return params, fmt.Errorf("params.%s: %w", name, err)
		}
		params[name] = expr.Format(v)
	}
	return params, nil
}

// resultOf is the record of a run for results.
func (e *executor) resultOf(params map[string]string, id string, extra []any, err error, took time.Duration) record.Record {
	status, msg := "succeeded", ""
	if err != nil {
		status, msg = "failed", err.Error()
	}
	fields := []record.Field{{Name: "runId", Value: id}, {Name: "status", Value: status}}
	for i, f := range e.extra {
		var v any
		switch {
		case i < len(extra):
			v = extra[i]
		case f.Value == record.Int:
			v = int64(0) // e.g. rows of a run that did not start
		}
		fields = append(fields, record.Field{Name: f.Name, Value: v})
	}
	fields = append(fields, record.Field{Name: "durationMs", Value: took.Milliseconds()}, record.Field{Name: "error", Value: msg})
	for _, name := range e.names {
		if e.resultField(name) {
			continue // a parameter cannot replace a field of the run
		}
		var v any
		if p, ok := params[name]; ok {
			v = p
		}
		fields = append(fields, record.Field{Name: name, Value: v})
	}
	return record.New(fields...)
}
