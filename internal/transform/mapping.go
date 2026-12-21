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
	// ended; an error is that of the pipeline.
	Run(ctx context.Context, s *Stream) error
}

// Mapped is a transform that runs a mapping: the schema of the records at core.to-result
// of its pipeline, under the names there, for the editor (S56c1); false while the
// pipeline is not known or has no core.to-result.
type Mapped interface {
	MappedSchema() (record.Schema, bool)
}

// MappingCall names the pipeline of a mapping and what it gets.
type MappingCall struct {
	// Name is the name of the pipeline (ADR 0032).
	Name string
	// Params are the values of its parameters.
	Params map[string]string
	// In is the schema of the records it gets at core.from-result.
	In record.Schema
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
