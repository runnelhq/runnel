package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"time"

	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

func (t *pipelineExecutor) Process(ctx context.Context, in <-chan transform.Batch, out *transform.Output) error {
	if t.mappings == nil {
		if err := ctx.Err(); err != nil {
			return err
		}
		return errors.New("running pipelines is not available here")
	}
	var n executorCounts
	var group []record.Record
	var key string
	for b := range in {
		for _, r := range b {
			// With groupBy: field, a group ends where the value changes.
			if t.GroupBy == "field" {
				v, _ := r.Get(t.GroupField)
				if k := record.Key(v); len(group) > 0 && k != key {
					if err := t.runFor(ctx, out, group, &n); err != nil {
						return err
					}
					group = nil
				}
				key = record.Key(v)
				if len(group) == maxGroup {
					return fmt.Errorf("more than %d records in a row have the value %s in %s; a group is held in memory until its run ends", maxGroup, expr.Format(v), t.GroupField)
				}
			}
			group = append(group, r)
			if len(group) == t.size && t.GroupBy != "field" {
				if err := t.runFor(ctx, out, group, &n); err != nil {
					return err
				}
				group = nil
			}
		}
	}
	if len(group) > 0 {
		if err := t.runFor(ctx, out, group, &n); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if n.runs == 0 {
		return nil // a copy without records has nothing to report
	}
	out.Logf(slog.LevelInfo, "%d runs of pipeline %s: %d succeeded, %d failed; %d records for rows", n.runs, t.Pipeline, n.runs-n.failed, n.failed, n.rows)
	return nil
}

// executorCounts are the runs of a transform and the records they passed to rows.
type executorCounts struct {
	runs, failed, rows int64
}

// runFor runs the pipeline for a group of records and passes them on: on the links of
// main once the run succeeded, to the error link when it failed; a record of the run
// goes to results.
func (t *pipelineExecutor) runFor(ctx context.Context, out *transform.Output, group []record.Record, n *executorCounts) error {
	n.runs++
	start, before := time.Now(), n.rows
	params, run, err := t.run(ctx, out, group, n)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if t.Results != "" {
		if err := out.EmitTo(t.Results, t.resultOf(params, run, err, n.rows-before, time.Since(start))); err != nil {
			return err
		}
	}
	if err != nil {
		n.failed++
		what := fmt.Sprintf("record %d", n.runs)
		if t.size > 1 {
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
		for i, target := range t.main {
			rec := r
			if i < len(t.main)-1 {
				rec = r.Clone() // each link gets its own record
			}
			if err := out.EmitTo(target, rec); err != nil {
				return err
			}
		}
	}
	return nil
}

// resultOf is the record of a run for results.
func (t *pipelineExecutor) resultOf(params map[string]string, run *transform.MappingRun, err error, rows int64, took time.Duration) record.Record {
	id, status, msg := "", "succeeded", ""
	if run != nil {
		id = run.RunID
	}
	if err != nil {
		status, msg = "failed", err.Error()
	}
	fields := []record.Field{
		{Name: "runId", Value: id}, {Name: "status", Value: status}, {Name: "rows", Value: rows},
		{Name: "durationMs", Value: took.Milliseconds()}, {Name: "error", Value: msg},
	}
	for _, name := range t.paramNames() {
		if resultFields[name] {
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

// resultFields are the fields of the record of a run before the parameters.
var resultFields = map[string]bool{"runId": true, "status": true, "rows": true, "durationMs": true, "error": true}

// run runs the pipeline once with the records of the group as its input; params see
// the first of them. It returns the parameters it ran with.
func (t *pipelineExecutor) run(ctx context.Context, out *transform.Output, group []record.Record, n *executorCounts) (map[string]string, *transform.MappingRun, error) {
	params := maps.Clone(t.fixed)
	for name, e := range t.exprs {
		v, err := e.Value(ctx, out, group[0])
		if err != nil {
			return params, nil, fmt.Errorf("params.%s: %w", name, err)
		}
		params[name] = expr.Format(v)
	}
	m, err := t.mappings(transform.MappingCall{Name: t.Pipeline, Params: params, In: t.in})
	if err != nil {
		return params, nil, err
	}
	batch := make(transform.Batch, len(group))
	for i, r := range group {
		batch[i] = r.Clone() // the pipeline may change it; main gets the record as it came
		if t.inNames != nil && batch[i].Rename(t.inNames) {
			t.warnOnce(out, "input")
		}
	}
	ch := make(chan transform.Batch, 1)
	ch <- batch
	close(ch)
	s := &transform.Stream{In: ch, Log: func(l slog.Level, msg string) { out.Logf(l, "%s", msg) }, Emit: func(rec record.Record) error {
		if !t.toRows {
			return nil
		}
		if t.outNames != nil && rec.Rename(t.outNames) {
			t.warnOnce(out, "output")
		}
		n.rows++
		return out.EmitTo(t.Rows, rec)
	}}
	run, err := m.Run(ctx, s)
	return params, run, err
}

// warnOnce reports once per run that a renamed field replaced one of the same name.
func (t *pipelineExecutor) warnOnce(out *transform.Output, list string) {
	t.warn.Do(func() { out.Logf(slog.LevelWarn, "%s: a renamed field replaced a field of the same name", list) })
}
