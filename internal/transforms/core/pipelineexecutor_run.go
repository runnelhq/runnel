package core

import (
	"context"
	"errors"
	"log/slog"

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
	var rows int64
	n, err := t.ex.process(ctx, in, out, func(ctx context.Context, out *transform.Output, group []record.Record, params map[string]string) (string, []any, error) {
		before := rows
		id, err := t.run(ctx, out, group, params, &rows)
		return id, []any{rows - before}, err
	})
	if err != nil || n.runs == 0 {
		return err // a copy without records has nothing to report
	}
	out.Logf(slog.LevelInfo, "%d runs of pipeline %s: %d succeeded, %d failed; %d records for rows", n.runs, t.Pipeline, n.runs-n.failed, n.failed, rows)
	return nil
}

// run runs the pipeline once with the records of the group as its input and returns the
// id of its run; rows counts the records it passed to rows.
func (t *pipelineExecutor) run(ctx context.Context, out *transform.Output, group []record.Record, params map[string]string, rows *int64) (string, error) {
	m, err := t.mappings(transform.MappingCall{Name: t.Pipeline, Params: params, In: t.in})
	if err != nil {
		return "", err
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
		*rows++
		return out.EmitTo(t.Rows, rec)
	}}
	run, err := m.Run(ctx, s)
	if run == nil {
		return "", err
	}
	return run.RunID, err
}

// warnOnce reports once per run that a renamed field replaced one of the same name.
func (t *pipelineExecutor) warnOnce(out *transform.Output, list string) {
	t.warn.Do(func() { out.Logf(slog.LevelWarn, "%s: a renamed field replaced a field of the same name", list) })
}
