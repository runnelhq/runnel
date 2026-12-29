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

// callers is the chain of calls for the pipelines and workflows the run of spec calls,
// itself last.
func (spec PipelineSpec) callers() []check.Caller {
	if spec.chain == nil {
		return check.CallerOf(spec.pipelineFile())
	}
	return spec.chain
}

// mappings returns what prepares the pipelines of the mappings of the run of spec.
func (spec PipelineSpec) mappings(envName string) transform.Mappings {
	file := spec.pipelineFile()
	chain := spec.callers()
	return func(call transform.MappingCall) (transform.Mapping, error) {
		if spec.blocks == nil {
			// Looked up once, for the first mapping; the others share them.
			spec.blocks = check.Blocks(spec.ProjectDir, file)
		}
		if call.Check {
			// Only the schema, e.g. for the executor, which prepares a run per record.
			return check.Mappings(spec.blocks, spec.Registry, chain)(call)
		}
		t, err := check.FindMapping(spec.blocks, chain, call)
		if err != nil {
			return nil, err
		}
		m := &mapping{}
		p, err := Pipeline(PipelineSpec{
			Name: t.Path, File: filepath.FromSlash(t.File), Data: t.Data, ProjectDir: spec.ProjectDir, Env: envName, Params: call.Params,
			Registry: spec.Registry, Actions: spec.Actions, Observer: m.observe(forwardPipeline(m.log)), Secrets: spec.Secrets, TriggerData: spec.TriggerData,
			blocks: spec.blocks, chain: t.Chain, callerSchema: &call.In, state: spec.state,
		})
		if err != nil {
			return nil, check.MappingError(t.Name, err)
		}
		m.name, m.runner = t.Name, p.Runner
		for _, tr := range p.Pipeline.Transforms {
			m.order = append(m.order, tr.ID)
		}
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
	// finished are the transforms of the run that have finished (S56c2); the engine
	// reports them one at a time.
	finished map[string]transform.MappedTransform
	// order are the ids of the transforms of the pipeline in its file.
	order []string
}

// observe records the transforms that finish in the run, then passes each event on.
func (m *mapping) observe(next func(pipeline.Event)) func(pipeline.Event) {
	return func(e pipeline.Event) {
		if e.Kind == pipeline.TransformFinished {
			t := transform.MappedTransform{ID: e.TransformID, Type: e.TransformType, Status: string(e.Status), DurationMs: e.Duration.Milliseconds(), Counts: e.Counts}
			if e.Err != nil {
				t.Error = e.Err.Error()
			}
			m.finished[e.TransformID] = t
		}
		if next != nil {
			next(e)
		}
	}
}

func (m *mapping) Output() (record.Schema, bool) { return m.out, m.ok }

// log writes a line of the pipeline to the log of the transform running it.
func (m *mapping) log(level slog.Level, msg string) {
	if m.logTo != nil {
		m.logTo(level, msg)
	}
}

func (m *mapping) Run(ctx context.Context, s *transform.Stream) (*transform.MappingRun, error) {
	m.logTo, m.finished = s.Log, map[string]transform.MappedTransform{}
	res := m.runner.RunStream(ctx, s)
	run := &transform.MappingRun{Pipeline: m.name, RunID: res.RunID, Status: string(res.Status), DurationMs: res.Duration.Milliseconds(),
		LinkRows: res.LinkRows}
	for _, id := range m.order {
		if t, ok := m.finished[id]; ok {
			run.Transforms = append(run.Transforms, t)
		}
	}
	switch res.Status {
	case pipeline.Succeeded:
		return run, nil
	case pipeline.Cancelled:
		if err := ctx.Err(); err != nil {
			return run, err
		}
	}
	return run, fmt.Errorf("pipeline %s failed: %w", m.name, res.Err)
}
