package prepare

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"

	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// Mappings (ADR 0021): the transform core.run-pipeline runs another pipeline of the
// project as part of its run. That pipeline is prepared with the pipeline that calls
// it, in the same project and environment, with only the parameters given by the
// transform. Its log goes to the log of the transform, prefixed with
// "<pipeline>/<transform>: ", like a pipeline called by a workflow.

// pipelineFile returns the pipeline file of spec on disk, to find mappings calling it.
func (spec PipelineSpec) pipelineFile() string {
	switch {
	case spec.File != "":
		return spec.File
	case spec.ProjectDir != "" && !filepath.IsAbs(spec.Name):
		return filepath.Join(spec.ProjectDir, filepath.FromSlash(spec.Name))
	}
	return spec.Name
}

// mappings returns what prepares the pipelines of the mappings of the run of spec.
func (spec PipelineSpec) mappings(envName string) transform.Mappings {
	file := spec.pipelineFile()
	chain := spec.chain
	if chain == nil {
		chain = check.CallerOf(file)
	}
	return func(call transform.MappingCall) (transform.Mapping, error) {
		if spec.blocks == nil {
			// Looked up once, for the first mapping; the others share them.
			spec.blocks = check.Blocks(spec.ProjectDir, file)
		}
		t, err := check.FindMapping(spec.blocks, chain, call)
		if err != nil {
			return nil, err
		}
		m := &mapping{}
		p, err := Pipeline(PipelineSpec{
			Name: t.Path, File: filepath.FromSlash(t.File), Data: t.Data, ProjectDir: spec.ProjectDir, Env: envName, Params: call.Params,
			Registry: spec.Registry, Observer: forwardPipeline(m.log), Secrets: spec.Secrets, TriggerRun: spec.TriggerRun,
			blocks: spec.blocks, chain: t.Chain, callerSchema: &call.In,
		})
		if err != nil {
			return nil, check.MappingError(t.Name, err)
		}
		m.name, m.runner = t.Name, p.Runner
		if t.ToResult != "" {
			m.out, m.ok = p.Runner.Schema(t.ToResult)
		}
		return m, nil
	}
}

// mapping is the pipeline of a mapping, prepared to run.
type mapping struct {
	name   string
	runner *pipeline.Runner
	out    record.Schema
	ok     bool
	// logTo is the log of the transform, set by Run.
	logTo func(level slog.Level, msg string)
}

func (m *mapping) Output() (record.Schema, bool) { return m.out, m.ok }

// log writes a line of the pipeline to the log of the transform running it.
func (m *mapping) log(level slog.Level, msg string) {
	if m.logTo != nil {
		m.logTo(level, msg)
	}
}

func (m *mapping) Run(ctx context.Context, s *transform.Stream) error {
	m.logTo = s.Log
	res := m.runner.RunStream(ctx, s)
	switch res.Status {
	case pipeline.Succeeded:
		return nil
	case pipeline.Cancelled:
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return fmt.Errorf("pipeline %s failed: %w", m.name, res.Err)
}
