// Package testrun runs the tests of pipelines (ADR 0033): it prepares the run like
// runnel run, replaces inputs, outputs and the transforms in expect before the start and
// compares the records caught with the expected ones. The engine does not know tests.
// A test run has no history, no triggers and no error workflow.
package testrun

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/runs/prepare"
	"github.com/runnelhq/runnel/internal/state"
	"github.com/runnelhq/runnel/internal/transform"
	"github.com/runnelhq/runnel/internal/vars"
)

// Results of a test.
const (
	// Passed: the run succeeded and every transform passed on the expected records.
	Passed = "passed"
	// Failed: the run failed, or records differ.
	Failed = "failed"
	// Error: the test could not run, e.g. a transform acts outside the run without test
	// data, test data are missing or too large, or the time is up.
	Error = "error"
)

// Options configure test runs.
type Options struct {
	// ProjectDir is the project folder; the test, its target and its data are in it.
	ProjectDir string
	// Env overrides the environment of the test; empty: that of the test, else the
	// default environment of the project.
	Env string
	// Registry holds the transform types; those of the plugins are added.
	Registry *transform.Registry
	// Actions holds the action types for tests of workflows; those of the plugins and the
	// composite actions of the project are added.
	Actions *action.Registry
	// Secrets is the local secret store; secrets are only read for transforms that run
	// for real (allowExternal).
	Secrets model.LocalSecrets
	// Observer receives the events of the run of a pipeline, e.g. for the log; nil: none.
	Observer func(pipeline.Event)
	// WorkflowObserver receives the events of the run of a workflow; nil: none.
	WorkflowObserver func(workflow.Event)
}

// Result is the outcome of a test.
type Result struct {
	Status string
	// Err tells why the test could not run (Error) or why its run failed (Failed).
	Err error
	// Diffs are the differences, at most MaxDiffs per transform; DiffCount counts all.
	Diffs     []Diff
	DiffCount int
	Duration  time.Duration
	// Records are the rows of each transform under expect of a pipeline test whose
	// comparison ran (E46b); values of secrets are masked.
	Records []Records
	// RunStatus, Outputs and Steps are kept for workflow tests whose comparison ran:
	// how the run ended (success or failed), its outputs and how each step that started
	// or was skipped ended.
	RunStatus string
	Outputs   map[string]any
	Steps     map[string]string
	// Inputs counts the records of the test data of a pipeline test by transform id
	// (not for inputs with path); NotRun are the outputs that write nothing in the test
	// (E46b2). Both are kept once the pipeline was rewritten.
	Inputs map[string]int
	NotRun []Replaced

	// caught, mask and changed are kept when the comparison ran, for Update: the records
	// caught, the mask of the secrets of the run and the transforms with differences.
	caught  *catcher
	mask    *vars.Mask
	changed []string
	// workflow, outputs and notUpdated are kept for tests of workflows: the comparison
	// ran, the outputs of the run (masked by the engine), and why Update writes nothing.
	// changed holds the outputs with differences there.
	workflow   bool
	outputs    map[string]any
	notUpdated string
}

// Compared reports whether the comparison ran: only then Update can write.
func (r Result) Compared() bool { return r.caught != nil || r.workflow }

// Resolved reports whether the n expectations Update wrote cover every difference, so
// that the test passes next time: for pipelines all transforms with differences are
// written; for workflows only outputs with fixed values, not status, ran or skipped.
func (r Result) Resolved(n int) bool {
	return n > 0 && (!r.workflow || n == r.DiffCount)
}

// NotUpdated tells why Update writes nothing for a failed test; "" if it may write.
func (r Result) NotUpdated() string {
	switch {
	case !r.Compared():
		return "the test failed before the comparison"
	case r.notUpdated != "":
		return r.notUpdated
	case r.workflow && len(r.changed) == 0:
		return "--update writes only fixed values under outputs"
	}
	return ""
}

// Pipeline runs the test of a pipeline.
func Pipeline(ctx context.Context, t *model.Test, opts Options) Result {
	started := time.Now()
	res := runPipeline(ctx, t, opts)
	res.Duration = time.Since(started)
	return res
}

func runPipeline(ctx context.Context, t *model.Test, opts Options) Result {
	kind, name := t.Target()
	if kind != model.KindPipeline {
		return Result{Status: Error, Err: errors.New("tests of workflows are not supported yet")}
	}
	blocks, err := model.ScanProject(opts.ProjectDir)
	if err != nil {
		return Result{Status: Error, Err: err}
	}
	b, err := blocks.Resolve(model.KindPipeline, name)
	if err != nil {
		return Result{Status: Error, Err: t.ErrorAt(t.TargetField(), "%v", err)}
	}
	src, err := os.ReadFile(filepath.Join(opts.ProjectDir, filepath.FromSlash(b.Path)))
	if err != nil {
		return Result{Status: Error, Err: fmt.Errorf("%s: %w", b.Path, err)}
	}
	want := map[string]data{}
	for _, id := range sortedKeys(t.ExpectRecords) {
		if want[id], err = loadData(opts.ProjectDir, t.ExpectRecords[id]); err != nil {
			return Result{Status: Error, Err: t.ErrorAt("$.expect."+id, "expect of %q: %v", id, err)}
		}
	}
	p := &plan{test: t, projectDir: opts.ProjectDir, sources: map[string][]record.Record{}, schemas: map[string]record.Schema{},
		caught: &catcher{records: map[string][]record.Record{}}}
	res := p.run(ctx, opts, b.Path, src, want)
	if len(p.sources) > 0 {
		res.Inputs = make(map[string]int, len(p.sources))
		for id, recs := range p.sources {
			res.Inputs[id] = len(recs)
		}
	}
	res.NotRun = p.notRun
	return res
}

// run prepares and runs the pipeline of the test in file (relative to the project) and
// compares the records caught with want.
func (p *plan) run(ctx context.Context, opts Options, file string, src []byte, want map[string]data) Result {
	t := p.test
	file = filepath.Join(opts.ProjectDir, filepath.FromSlash(file))
	prep, err := prepare.Pipeline(prepare.PipelineSpec{Start: prepare.Start{
		Name: filepath.ToSlash(file), File: file, Data: src, ProjectDir: opts.ProjectDir, Env: cmp.Or(opts.Env, t.Environment),
		Params: params(t.Params), Transforms: opts.Registry, Secrets: opts.Secrets, NoOnError: true, State: state.Config{Empty: true},
	}, Observer: opts.Observer, Rewrite: p.rewrite})
	if err != nil {
		return Result{Status: Error, Err: err}
	}
	timeout, _ := t.Timeout.Value()
	timeout = cmp.Or(timeout, model.DefaultTestTimeout)
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	run := prep.Runner.Run(runCtx)
	switch {
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		return Result{Status: Error, Err: fmt.Errorf("the test took longer than its timeout of %s", timeout)}
	case run.Status != pipeline.Succeeded:
		return Result{Status: Failed, Err: fmt.Errorf("the pipeline %s: %w", run.Status, run.Err)}
	}
	return compareAll(t, want, p.caught, prep.Mask)
}

// compareAll compares the records caught with the expected ones, transform by transform.
func compareAll(t *model.Test, want map[string]data, caught *catcher, mask *vars.Mask) Result {
	res := Result{Status: Passed, caught: caught, mask: mask}
	for _, id := range sortedKeys(t.ExpectRecords) {
		diffs, n, recs := compare(id, t.ExpectRecords[id], want[id], caught.get(id))
		for _, d := range diffs {
			d.Expected, d.Got = mask.Value(d.Expected), mask.Value(d.Got)
			res.Diffs = append(res.Diffs, d)
		}
		for i, r := range recs.Rows {
			recs.Rows[i].Expected, recs.Rows[i].Got = maskedMap(mask, r.Expected), maskedMap(mask, r.Got)
		}
		res.Records = append(res.Records, recs)
		res.DiffCount += n
		if n > 0 {
			res.changed = append(res.changed, id)
		}
	}
	if res.DiffCount > 0 {
		res.Status = Failed
	}
	return res
}

// maskedMap returns the values of a record as JSON values with the values of secrets
// masked; nil stays nil.
func maskedMap(mask *vars.Mask, m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = mask.Value(record.JSONValue(v))
	}
	return out
}

// params returns the parameters of the test as text, as given at start.
func params(in map[string]any) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		if s, ok := check.StaticText(v); ok {
			out[k] = s
		} else {
			out[k] = fmt.Sprint(v)
		}
	}
	return out
}
