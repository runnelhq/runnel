package testrun

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/runs/prepare"
	"github.com/runnelhq/runnel/internal/state"
	"github.com/runnelhq/runnel/internal/transform"
)

// mockType is the type of the steps a test replaces with a mock; like the types of
// pipeline tests it exists only in the registry of a test run.
const mockType = "core.test-mock"

// unmockable are the types a mock cannot replace: they decide the path and the end of the
// run, which a test checks.
var unmockable = []string{"core.start", "core.success", "core.abort"}

// Workflow runs the test of a workflow (ADR 0033): mocked steps give their fixed result
// instead of running, then status, outputs and the path of the run are compared with
// expect.
func Workflow(ctx context.Context, t *model.Test, opts Options) Result {
	started := time.Now()
	res := runWorkflow(ctx, t, opts)
	res.Duration = time.Since(started)
	return res
}

func runWorkflow(ctx context.Context, t *model.Test, opts Options) Result {
	kind, name := t.Target()
	if kind != model.KindWorkflow {
		return Result{Status: Error, Err: errors.New("not a test of a workflow")}
	}
	blocks, err := model.ScanProject(opts.ProjectDir)
	if err != nil {
		return Result{Status: Error, Err: err}
	}
	b, err := blocks.Resolve(model.KindWorkflow, name)
	if err != nil {
		return Result{Status: Error, Err: t.ErrorAt(t.TargetField(), "%v", err)}
	}
	file := filepath.Join(opts.ProjectDir, filepath.FromSlash(b.Path))
	src, err := os.ReadFile(file)
	if err != nil {
		return Result{Status: Error, Err: fmt.Errorf("%s: %w", b.Path, err)}
	}
	p := &workflowPlan{test: t, reach: &reacher{blocks: blocks, transforms: opts.Registry, done: map[string]bool{}}}
	rec := &pathRecorder{status: map[string]workflow.Status{}}
	prep, err := prepare.Prepare(prepare.Spec{
		Start: prepare.Start{Name: filepath.ToSlash(file), File: file, Data: src, ProjectDir: opts.ProjectDir, Env: cmp.Or(opts.Env, t.Environment),
			Params: params(t.Params), Actions: opts.Actions, Transforms: opts.Registry, Secrets: opts.Secrets, NoOnError: true, State: state.Config{Empty: true}},
		Observer: func(e workflow.Event) {
			rec.event(e)
			if opts.WorkflowObserver != nil {
				opts.WorkflowObserver(e)
			}
		},
		Rewrite: p.rewrite,
	})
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
	case run.Status == workflow.Cancelled:
		return Result{Status: Error, Err: run.Err}
	}
	res := compareRun(ctx, t.ExpectRun, run, rec)
	if res.Status == Failed && run.Status == workflow.Failed && run.Err != nil {
		res.Err = fmt.Errorf("the workflow failed: %w", run.Err)
	}
	return res
}

// workflowPlan is a workflow test made ready for the run.
type workflowPlan struct {
	test  *model.Test
	reach *reacher
}

// rewrite replaces the mocked steps (ADR 0033, section 2). It fails before the run if
// the test names steps the workflow does not have, or if a step that runs acts outside
// the run without mock and without allowExternal.
func (p *workflowPlan) rewrite(w *model.Workflow, reg *action.Registry) (*model.Workflow, *action.Registry, error) {
	if errs := p.checkIDs(w); len(errs) > 0 {
		return nil, nil, errs
	}
	reg = reg.With([]action.Definition{p.mockDefinition()}, nil)
	out := *w
	out.Actions = slices.Clone(w.Actions)
	for i, a := range out.Actions {
		if _, ok := p.test.Mocks[a.ID]; ok {
			a.Type, a.With = mockType, map[string]any{"id": a.ID}
			out.Actions[i] = a
		}
	}
	p.reach.actions = reg
	var found []string
	for _, a := range out.Actions {
		if a.Type != mockType && !slices.Contains(p.test.AllowExternal, a.ID) && p.reach.external(a.Type, a.With) {
			found = append(found, fmt.Sprintf("%s (%s)", a.ID, a.Type))
		}
	}
	if len(found) > 0 {
		return nil, nil, p.test.ErrorAt(p.test.TargetField(), "%s outside the run: give a mock under mocks, or allow the real call under allowExternal: %s",
			plural(len(found), "a step acts", "steps act"), strings.Join(found, ", "))
	}
	return &out, reg, nil
}

// checkIDs checks that the steps and outputs named by the test exist and that mocks
// replace steps that may be replaced.
func (p *workflowPlan) checkIDs(w *model.Workflow) model.Errors {
	t := p.test
	types := make(map[string]string, len(w.Actions))
	ids := make([]string, 0, len(w.Actions))
	for _, a := range w.Actions {
		types[a.ID], ids = a.Type, append(ids, a.ID)
	}
	var errs model.Errors
	missing := func(path, id string) bool {
		if _, ok := types[id]; ok {
			return false
		}
		errs = append(errs, t.ErrorAt(path, "workflow %q has no step %q%s", w.Name, id, model.Suggest(id, ids)))
		return true
	}
	for _, id := range sortedKeys(t.Mocks) {
		p := "$.mocks." + id
		if !missing(p, id) && slices.Contains(unmockable, types[id]) {
			errs = append(errs, t.ErrorAt(p, "step %q (%s) cannot be mocked: it decides the path or the end of the run", id, types[id]))
		}
	}
	for i, id := range t.AllowExternal {
		p := fmt.Sprintf("$.allowExternal[%d]", i)
		if !missing(p, id) {
			if _, ok := t.Mocks[id]; ok {
				errs = append(errs, t.ErrorAt(p, "step %q is mocked and does not run; remove it from allowExternal or from mocks", id))
			}
		}
	}
	if r := t.ExpectRun; r != nil {
		for i, id := range r.Ran {
			missing(fmt.Sprintf("$.expect.ran[%d]", i), id)
		}
		for i, id := range r.Skipped {
			missing(fmt.Sprintf("$.expect.skipped[%d]", i), id)
		}
		errs = append(errs, checkOutputs(t, w)...)
	}
	return errs
}

// checkOutputs checks that the outputs in expect are outputs of the workflow and that
// their conditions compile.
func checkOutputs(t *model.Test, w *model.Workflow) model.Errors {
	names := make([]string, 0, len(w.Outputs))
	for _, o := range w.Outputs {
		names = append(names, o.Name)
	}
	var errs model.Errors
	for _, name := range sortedKeys(t.ExpectRun.Outputs) {
		p := "$.expect.outputs." + name
		if !slices.Contains(names, name) {
			hint := " (it has none)"
			if len(names) > 0 {
				hint = fmt.Sprintf(" (outputs: %s)", strings.Join(names, ", "))
			}
			errs = append(errs, t.ErrorAt(p, "workflow %q has no output %q%s", w.Name, name, hint))
			continue
		}
		if _, err := condition(t.ExpectRun.Outputs[name]); err != nil {
			errs = append(errs, t.ErrorAt(p, "%v", err))
		}
	}
	return errs
}

// mockDefinition is the type of the mocked steps: they give the output or fail with the
// error of their mock.
func (p *workflowPlan) mockDefinition() action.Definition {
	return action.Definition{
		Type: mockType, Category: action.CategoryGeneral, Reach: action.Inside, Label: "Test Mock",
		Description: "Gives the fixed result of a test instead of running the step", Config: ref{},
		New: func(with map[string]any) (action.Action, error) {
			var r ref
			if err := action.DecodeConfig(with, &r); err != nil {
				return nil, err
			}
			return mock(p.test.Mocks[r.ID]), nil
		},
	}
}

// mock is a step replaced by a test.
type mock model.TestMock

func (m mock) Execute(context.Context, *action.ExecContext) (action.Result, error) {
	if !m.HasOutput {
		return action.Result{}, errors.New(m.Error)
	}
	out, err := plainValue(m.Output)
	if err != nil {
		return action.Result{}, fmt.Errorf("mock: %w", err)
	}
	return action.Result{Output: out}, nil
}

// pathRecorder keeps which steps ran and which were skipped, from the events of the run.
type pathRecorder struct {
	mu     sync.Mutex
	status map[string]workflow.Status
}

func (r *pathRecorder) event(e workflow.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch e.Kind {
	case workflow.ActionStarted:
		if _, ok := r.status[e.ActionID]; !ok {
			r.status[e.ActionID] = "running"
		}
	case workflow.ActionFinished:
		if r.status[e.ActionID] != workflow.Failed {
			r.status[e.ActionID] = e.Status
		}
	case workflow.ActionSkipped:
		if _, ok := r.status[e.ActionID]; !ok {
			r.status[e.ActionID] = workflow.Skipped
		}
	}
}

// of returns how a step ended: succeeded, failed, skipped or "not reached".
func (r *pathRecorder) of(id string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.status[id]; ok {
		return string(s)
	}
	return notReached
}

// all returns how each step that started or was skipped ended.
func (r *pathRecorder) all() map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]string, len(r.status))
	for id, s := range r.status {
		out[id] = string(s)
	}
	return out
}

// reacher finds out whether a step acts outside the run (ADR 0033, section 3): by its
// type, and for calls of workflows and pipelines by their content.
type reacher struct {
	blocks     *model.Blocks
	actions    *action.Registry
	transforms *transform.Registry
	// done holds the workflows and pipelines looked at by kind:name: whether they act
	// outside; false while one is looked at, against circles.
	done map[string]bool
}

// external reports whether a step of type typ with configuration with acts outside.
func (r *reacher) external(typ string, with map[string]any) bool {
	def, ok := r.actions.Lookup(typ)
	switch {
	case !ok:
		return true
	case def.Reach == action.ByContent:
		return r.call(typ, with)
	}
	return def.Reach.External()
}

// call reports whether the workflow or pipeline a call names acts outside; a name from a
// variable or an expression, and one that cannot be found, count as outside.
func (r *reacher) call(typ string, with map[string]any) bool {
	kind, key := model.KindWorkflow, "workflow"
	if typ == "core.run-pipeline" || typ == "core.pipeline-executor" {
		kind, key = model.KindPipeline, "pipeline"
	}
	name, ok := check.StaticText(with[key])
	if !ok || r.blocks == nil {
		return true
	}
	b, err := r.blocks.Resolve(kind, name)
	if err != nil {
		return true
	}
	key = kind + ":" + name
	if ext, ok := r.done[key]; ok {
		return ext // false in a circle: decided where it started
	}
	r.done[key] = false
	ext := r.content(kind, filepath.FromSlash(r.blocks.File(b.Path)))
	r.done[key] = ext
	return ext
}

// content reports whether a workflow or pipeline file acts outside the run.
func (r *reacher) content(kind, file string) bool {
	if kind == model.KindPipeline {
		pl, err := model.LoadPipeline(file)
		if err != nil || r.transforms == nil {
			return true
		}
		for _, t := range pl.Transforms {
			def, ok := r.transforms.Lookup(t.Type)
			if !ok || def.Reach == action.ByContent && r.call(t.Type, t.With) || def.Reach.External() && def.Reach != action.ByContent {
				return true
			}
		}
		return false
	}
	w, err := model.LoadWorkflow(file)
	if err != nil {
		return true
	}
	for _, a := range w.Actions {
		if r.external(a.Type, a.With) {
			return true
		}
	}
	return false
}
