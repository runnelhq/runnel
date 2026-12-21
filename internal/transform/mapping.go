package transform

import (
	"context"
	"log/slog"

	"github.com/runnelhq/runnel/internal/record"
)

// Mapping is a pipeline a transform runs as part of its own run (core.run-pipeline,
// ADR 0021): the records of the transform stream through core.from-result and
// core.to-result of that pipeline.
type Mapping interface {
	// Output returns the schema of the records that reach core.to-result; false for a
	// pipeline without one, which passes nothing back.
	Output() (record.Schema, bool)
	// Run runs the pipeline once with the records of the stream and returns when it has
	// ended, with what it reports of the run (nil if it did not start); an error is that
	// of the pipeline.
	Run(ctx context.Context, s *Stream) (*MappingRun, error)
}

// Mapped is a transform that runs a mapping. MappedSchema is the schema of the records
// at core.to-result of its pipeline, under the names there, for the editor (S56c1);
// false while the pipeline is not known or has no core.to-result. MappingRun is the
// last run of the pipeline (S56c2); nil before.
type Mapped interface {
	MappedSchema() (record.Schema, bool)
	MappingRun() *MappingRun
}

// Counts are the numbers of records of a transform.
type Counts struct {
	// Read is the number of records the transform received.
	Read int64 `json:"read"`
	// Written is the number of records the transform passed on.
	Written int64 `json:"written"`
	// Errors is the number of records the transform passed to its error links.
	Errors int64 `json:"errors,omitempty"`
	// Info is the number of records the transform received over its info link (S23b).
	Info int64 `json:"info,omitempty"`
}

// MappingRun is a run of the pipeline of a mapping, for the editor (S56c2): its run id,
// status, its transforms that finished, in the order of the pipeline, and the records
// over its links.
type MappingRun struct {
	Pipeline   string            `json:"pipeline"`
	RunID      string            `json:"runId"`
	Status     string            `json:"status"`
	DurationMs int64             `json:"durationMs"`
	Transforms []MappedTransform `json:"transforms"`
	LinkRows   []int64           `json:"linkRows,omitempty"`
}

// MappedTransform is a transform of the pipeline of a mapping that has finished.
type MappedTransform struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Status     string `json:"status"`
	DurationMs int64  `json:"durationMs"`
	Error      string `json:"error,omitempty"`
	Counts     Counts `json:"counts"`
}

// MappingCall names the pipeline of a mapping and what it gets.
type MappingCall struct {
	// Name is the name of the pipeline (ADR 0032).
	Name string
	// Params are the values of its parameters.
	Params map[string]string
	// In is the schema of the records it gets at core.from-result.
	In record.Schema
	// Later are parameters whose values are known only per run, e.g. from a record of
	// core.pipeline-executor: they count as given, their values are not checked.
	Later []string
	// Check only checks the pipeline and its schema, e.g. in Init of the executor, which
	// prepares a run per record; Run of the result is not used.
	Check bool
}

// Mappings prepares the pipeline of a mapping; Init of the transform calls it
// (InitContext.Mappings). The error describes why the pipeline cannot run.
type Mappings func(MappingCall) (Mapping, error)

// Stream connects a run to the transform that runs it as a mapping: core.from-result
// passes on the records of In, core.to-result gives its records to Emit.
type Stream struct {
	In <-chan Batch
	// Received is called for each record of In before core.from-result passes it on,
	// e.g. to rename fields; nil: none.
	Received func(*record.Record)
	// Emit passes a record on in the run of the transform; it is not called by two
	// goroutines at once.
	Emit func(record.Record) error
	// Log writes a line of the run to the log of the transform.
	Log func(slog.Level, string)
}

// WithStream sets the stream of a run started as a mapping; the engine sets it.
func (o *Output) WithStream(s *Stream) *Output {
	o.stream = s
	return o
}

// Stream returns the stream of a run started as a mapping (core.from-result reads its
// records from there); nil for other runs.
func (o *Output) Stream() *Stream { return o.stream }
