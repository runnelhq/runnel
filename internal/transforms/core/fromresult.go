package core

import (
	"context"
	"log/slog"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// core.from-result passes on the records given to the run (roadmap S24a; Hop: "Get
// rows from result"): the records of core.run-pipeline in a workflow or of an http
// trigger as a list, or the records of a mapping as a stream (ADR 0021). Without such
// records, e.g. when the pipeline is started on its own, it passes on none.
var fromResultDefinition = transform.Definition{
	Type:        "core.from-result",
	Category:    transform.CategoryExecution,
	Reach:       action.Inside,
	Label:       "Records from Caller",
	Description: "Passes on the records the caller gave to the pipeline: a workflow, a mapping, an executor or an http trigger",
	Config:      fromResult{},
	New:         newFromResult,
	Reference: action.Reference{
		Records: "Passes on the records given to the run: from a workflow (records of core.run-pipeline) and an http trigger (the JSON list of the request) their fields in the order of their names, from a mapping (the transform core.run-pipeline) the records as they arrive there, from core.pipeline-executor the record of the run; none when the pipeline is started on its own.",
		Errors:  "Never fails while the pipeline runs.",
	},
}

func newFromResult(with map[string]any) (transform.Transform, error) {
	t := &fromResult{}
	if err := transform.DecodeConfig(with, t); err != nil {
		return nil, err
	}
	return t, nil
}

type fromResult struct{}

// Init reports the schema of the records of a mapping; else an open schema, as the
// fields are only known when the pipeline runs.
func (*fromResult) Init(ic *transform.InitContext) (record.Schema, error) {
	if ic.Caller != nil {
		return *ic.Caller, nil
	}
	return record.OpenSchema(), nil
}

func (*fromResult) Process(ctx context.Context, _ <-chan transform.Batch, out *transform.Output) error {
	if s := out.Stream(); s != nil {
		return fromStream(s, out)
	}
	rows := out.Rows()
	if rows == nil {
		out.Logf(slog.LevelInfo, "no records were given to the pipeline (rows of core.run-pipeline)")
	}
	for _, r := range rows {
		if err := out.Emit(r.Clone()); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// fromStream passes on the records of a mapping; they belong to this run now. The
// stream ends when the transform before the mapping has ended.
func fromStream(s *transform.Stream, out *transform.Output) error {
	for b := range s.In {
		for i := range b {
			if s.Received != nil {
				s.Received(&b[i])
			}
			if err := out.Emit(b[i]); err != nil {
				return err
			}
		}
	}
	return nil
}
