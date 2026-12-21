package check

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// Workflows of core.workflow-executor (ADR 0021, section 4): a pipeline runs a workflow
// of the project once per record or group. Like mappings, "runnel validate" and the run
// before it (internal/runs/prepare) find and check them the same way.

// PipelineOptions are the options to check the pipeline file with: its mappings and the
// workflows of its executors are found among blocks.
func PipelineOptions(blocks *model.Blocks, reg *transform.Registry, file string) pipeline.Options {
	chain := CallerOf(file)
	return pipeline.Options{Registry: reg, Mappings: Mappings(blocks, reg, chain), Workflows: Workflows(blocks, chain)}
}

// Enter adds the pipeline or workflow name in file (kind for messages) to the chain of
// the calls that lead to it: an error if it is already in the chain, as it would call
// itself, or if the chain is deeper than MaxMappingDepth.
func Enter(chain []Caller, kind, name, file string) ([]Caller, error) {
	abs := Absolute(file)
	names := make([]string, 0, len(chain)+1)
	for _, c := range chain {
		names = append(names, c.Name)
	}
	path := strings.Join(append(names, name), " → ")
	if slices.ContainsFunc(chain, func(c Caller) bool { return c.File == abs }) {
		return nil, fmt.Errorf("%s %s calls itself (%s)", kind, name, path)
	}
	if len(chain) > MaxMappingDepth {
		return nil, fmt.Errorf("pipelines and workflows are nested more than %d levels deep (%s)", MaxMappingDepth, path)
	}
	return append(slices.Clone(chain), Caller{File: abs, Name: name}), nil
}

// readBlock reads the file of the pipeline or workflow name.
func readBlock(file, kind, name string) ([]byte, error) {
	data, err := os.ReadFile(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, fmt.Errorf("unknown %s %q (its file was removed)", kind, name)
	case err != nil:
		return nil, fmt.Errorf("cannot read %s %s: %w", kind, name, err)
	}
	return data, nil
}

// WorkflowTarget is the workflow of an executor, found and checked by FindWorkflow.
type WorkflowTarget struct {
	// Name is that of the workflow, Path its file in the project (ADR 0032), File on disk.
	Name, Path, File string
	Data             []byte
	Workflow         *model.Workflow
	// Chain is the chain of calls with this workflow last.
	Chain []Caller
	// Outputs is the schema of the outputs the workflow declares.
	Outputs record.Schema
}

// FindWorkflow finds the workflow of core.workflow-executor among blocks and checks what
// does not need a run: it exists and has no errors in its fields, does not call itself
// (also through pipelines), is not nested too deep, and its parameters fit those given.
// chain are the calls that lead to it, the calling pipeline last.
func FindWorkflow(blocks *model.Blocks, chain []Caller, call transform.WorkflowCall) (*WorkflowTarget, error) {
	if blocks == nil {
		return nil, fmt.Errorf("cannot look up workflow %q: no project and no file", call.Name)
	}
	x, err := blocks.Resolve(model.KindWorkflow, call.Name)
	if err != nil {
		return nil, err
	}
	t := &WorkflowTarget{Name: x.Name, Path: x.Path, File: blocks.File(x.Path)}
	if t.Chain, err = Enter(chain, "workflow", t.Name, t.File); err != nil {
		return nil, err
	}
	if t.Data, err = readBlock(t.File, "workflow", t.Name); err != nil {
		return nil, err
	}
	wf, err := model.ParseWorkflow(x.Path, t.Data)
	if err != nil || wf.Validate().HasErrors() {
		return nil, fmt.Errorf("workflow %s has errors; check it with \"runnel validate\"", t.Name)
	}
	t.Workflow = wf
	for _, o := range wf.Outputs {
		t.Outputs = t.Outputs.With(o.Name, record.Type(o.Type.OrString()))
	}
	return t, givenParams("workflow", wf.Name, wf.Parameters, call.Params, call.Later)
}

// Workflows checks the workflows of executors like before a run, but does not prepare
// them to run: Init of core.workflow-executor gets the schema of their outputs. chain is
// that of the pipeline whose executors are checked (CallerOf).
func Workflows(blocks *model.Blocks, chain []Caller) transform.Workflows {
	return func(call transform.WorkflowCall) (transform.CalledWorkflow, error) {
		t, err := FindWorkflow(blocks, chain, call)
		if err != nil {
			return nil, err
		}
		return StaticWorkflow(t.Outputs), nil
	}
}

// StaticWorkflow is a workflow with the schema of its outputs that is checked but
// cannot run.
type StaticWorkflow record.Schema

// Outputs is the schema of the outputs of the workflow.
func (w StaticWorkflow) Outputs() record.Schema { return record.Schema(w) }

// Run fails: the workflow is only checked.
func (StaticWorkflow) Run(context.Context, func(slog.Level, string)) (transform.WorkflowRun, error) {
	return transform.WorkflowRun{}, errors.New("running workflows is not available here")
}
