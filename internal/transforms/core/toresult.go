package core

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// core.to-result adds the records to the result of the pipeline and passes them on
// (roadmap S24a; Hop: "Copy rows to result"): core.run-pipeline returns them as
// output.records. They are held in memory, at most maxRecords.
var toResultDefinition = transform.Definition{
	Type:        "core.to-result",
	Category:    transform.CategoryExecution,
	Reach:       action.Inside,
	Label:       "Records to Workflow",
	Description: "Returns the records to the calling workflow (output.records) and passes them on",
	Example:     "maxRecords: 1000\n",
	Config:      toResult{},
	New:         newToResult,
	Reference: action.Reference{
		Records: "Passes all records on unchanged and adds them to the result of the pipeline: core.run-pipeline returns them as output.records.",
		Errors:  "Stops the pipeline when there are more records than maxRecords, or maxRecords is not a whole number of 1 or more.",
		Limits:  []string{"maxRecords limits the records held in memory for the result (default 100,000)."},
	},
}

// DefaultMaxResultRows limits the result records held in memory (ADR 0008).
const DefaultMaxResultRows = 100_000

type toResult struct {
	// MaxRecords is text, so that it can be a variable (number fields, R5b2).
	MaxRecords string `json:"maxRecords" doc:"Most records to return; more stop the pipeline, as they are held in memory" schema:"default=100000"`

	limit int64
}

func newToResult(with map[string]any) (transform.Transform, error) {
	t := &toResult{}
	if err := transform.DecodeConfig(with, t); err != nil {
		return nil, err
	}
	var err error
	if t.limit, err = transform.ParseMaxRecords(t.MaxRecords, DefaultMaxResultRows); err != nil {
		return nil, err
	}
	return t, nil
}

func (t *toResult) Process(_ context.Context, in <-chan transform.Batch, out *transform.Output) error {
	limit := t.limit
	var n int64
	for b := range in {
		for _, r := range b {
			if n++; n > limit {
				return fmt.Errorf("more than %d records for the result (maxRecords); they are held in memory – raise maxRecords or reduce the records", limit)
			}
			if err := out.AddResult(r.Clone()); err != nil {
				return err
			}
			if err := out.Emit(r); err != nil {
				return err
			}
		}
	}
	out.Logf(slog.LevelDebug, "%d records for the result", n)
	return nil
}

// Init passes the schema on: the records stay as they are.
func (t *toResult) Init(ic *transform.InitContext) (record.Schema, error) { return ic.In, nil }
