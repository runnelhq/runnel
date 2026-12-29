// Package workflow runs workflows: it follows the links from the start action,
// executes each action and decides on the next one by the action's outcome.
//
// Actions whose incoming links fire run in parallel; where branches meet, the join
// mode of the action decides when it starts (ADR 0003). Links can have conditions
// (expressions), actions retries, timeouts and forEach.
package workflow

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/paths"
	"github.com/runnelhq/runnel/internal/state"
	"github.com/runnelhq/runnel/internal/vars"
)

// DefaultMaxActionRuns limits how often a single action may run in one workflow run,
// so that a loop without an exit condition ends.
const DefaultMaxActionRuns = 10000

// Options configure a run.
type Options struct {
	Registry *action.Registry
	// Scope resolves ${…} references in the action configuration.
	Scope *vars.Scope
	// Observer receives the events of the run; may be nil.
	Observer func(Event)
	// MaxActionRuns overrides DefaultMaxActionRuns if > 0.
	MaxActionRuns int
	// DefaultJoin applies to actions without "join"; empty means all (ADR 0003).
	DefaultJoin model.JoinMode
	// Now returns the current time; defaults to time.Now (replaceable in tests).
	Now func() time.Time
	// RunID is the id of the run; if empty, Run creates one (NewRunID). The server
	// sets it to return the id before the run starts.
	RunID string
	// Environment is the name of the environment of the run (run.environment in expressions).
	Environment string
	// Workflows runs workflows called by actions (core.run-workflow); nil if not supported.
	Workflows action.WorkflowRunner
	// Pipelines runs pipelines called by actions (core.run-pipeline); nil if not supported.
	Pipelines action.PipelineRunner
	// Request is the request of the caller of an http trigger (request in expressions,
	// S38b1); nil otherwise.
	Request map[string]any
	// Trigger is trigger in expressions (ADR 0035): run, the run that started an after
	// trigger or the failed run of an error workflow; nil otherwise.
	Trigger map[string]any
	// Respond answers the waiting caller of an http trigger (http.response); nil if none.
	Respond action.Responder
	// BaseDir is the folder relative paths of actions refer to (ADR 0020): the project
	// folder, or the folder of the workflow file; empty: the working directory.
	BaseDir string
	// Mask hides the values of secrets in events and in the result (ADR 0022); nil: none.
	Mask *vars.Mask
	// Connections resolves the connections named by actions (ADR 0022); nil: none.
	Connections connection.Resolver
	// Plugins runs actions of plugins (ADR 0019) and is closed when the run ends; nil: none.
	Plugins action.PluginRunner
	// Steps receives the input and output of each step (E23a); nil: none.
	Steps StepRecorder
	// State keeps values between runs (ADR 0036); nil: none.
	State *state.State
	// Start is called when the run has started, to note in its log how the state of an outer
	// run starts; nil: nothing to do.
	Start func(log func(level slog.Level, msg string))
	// Finish is called when the run has succeeded, before it is reported as finished; an
	// error fails it. It stores the state of an outer run; nil: nothing to do.
	Finish func(ctx context.Context, log func(level slog.Level, msg string)) error
	// Call is set when the runner executes the content of a composite action (ADR
	// 0034); nil for a workflow.
	Call *Call
}

// Call is the call of a composite action whose content a runner executes (ADR 0034):
// expressions see with (and no vars, params, env or request), run is that of the
// outer run, and Result.Outputs holds the values of Outputs.
type Call struct {
	// With holds the values of the fields of the call, without those of format secret.
	With map[string]any
	// Secrets holds the values of the fields of format secret. A field for a secret of an
	// inner action that is exactly {{ with.<name> }} gets the value as it is; it never
	// becomes a value of expressions.
	Secrets map[string]string
	// Run is run of the outer run (id, workflow, environment, startedAt, lastError).
	Run map[string]any
	// Outputs are the outputs by name, usually expressions on the results of the inner
	// actions; a value that is one expression keeps its type.
	Outputs map[string]string
}

// roots returns the names expressions may use: those of a workflow, or with those of a
// composite action.
func (o *Options) roots() (link, step []string) {
	if o.Call != nil {
		return expr.CompositeRoots, expr.CompositeRowRoots
	}
	return expr.WorkflowRoots, expr.RowRoots
}

// Status is the final state of a run.
type Status string

// Run and action states.
const (
	Succeeded Status = "succeeded"
	Failed    Status = "failed"
	// Skipped: the action was not run because none of its incoming links can fire (ADR 0003).
	Skipped Status = "skipped"
	// Cancelled: the run was stopped from outside (e.g. Ctrl+C).
	Cancelled Status = "cancelled"
	// Waiting: the action waits for further incoming links (join all); not a final state.
	Waiting Status = "waiting"
)

// Result is the outcome of a run.
type Result struct {
	RunID    string
	Status   Status
	Err      error // reason for Failed
	Duration time.Duration
	// Outputs holds the workflow outputs (typed values by name) if the run succeeded.
	Outputs map[string]any
}

// EventKind classifies events of a run.
type EventKind string

// Event kinds.
const (
	RunStarted     EventKind = "run.started"
	RunFinished    EventKind = "run.finished"
	ActionStarted  EventKind = "action.started"
	ActionFinished EventKind = "action.finished"
	ActionSkipped  EventKind = "action.skipped"
	// ActionWaiting: an incoming link of an action with join all has fired, but others are
	// still pending; Message says how many (sent again for every further link that fires).
	ActionWaiting EventKind = "action.waiting"
	Log           EventKind = "log"
)

// Event is something that happened during a run.
type Event struct {
	Time       time.Time
	Kind       EventKind
	RunID      string
	ActionID   string // empty for run events
	ActionType string
	Level      slog.Level // for Log
	Message    string
	Err        error          // ActionFinished/RunFinished: failure reason
	Status     Status         // ActionFinished/RunFinished
	Duration   time.Duration  // ActionFinished/RunFinished
	Outputs    map[string]any // RunFinished: workflow outputs of a successful run
}

// Runner executes a prepared workflow.
type Runner struct {
	w       *model.Workflow
	opts    Options
	actions map[string]*model.Action
	out     map[string][]int // enabled outgoing links (indexes) per action id
	in      map[string][]int // enabled incoming non-loop links (indexes) per action id
	start   string
	emitMu  sync.Mutex
	// templates caches compiled expressions by text (ADR 0006: compiled once).
	templates sync.Map
	// deferred caches the fields each action type evaluates itself, by type (S133a).
	deferred sync.Map
}

// Prepare checks that the workflow can be run by this engine: all action types exist,
// their configuration is well-formed and only supported features are used.
// The workflow must have been loaded with model.LoadWorkflow and validated with
// Workflow.Validate without errors. All problems are returned as model.Errors.
func Prepare(w *model.Workflow, opts Options) (*Runner, error) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.MaxActionRuns <= 0 {
		opts.MaxActionRuns = DefaultMaxActionRuns
	}
	w, errs := resolveDurations(w, opts.Scope)
	r := &Runner{w: w, opts: opts, actions: map[string]*model.Action{}, out: map[string][]int{}, in: map[string][]int{}}
	for i := range w.Actions {
		a := &w.Actions[i]
		path := fmt.Sprintf("$.actions[%d]", i)
		r.actions[a.ID] = a
		if a.Type == model.ActionTypeStart {
			r.start = a.ID
		}
		def, ok := opts.Registry.Lookup(a.Type)
		if hint := opts.Registry.Hint(a.Type); !ok && hint != "" {
			errs = append(errs, w.ErrorAt(path+".type", "action %q: %s", a.ID, hint))
		} else if !ok {
			errs = append(errs, w.ErrorAt(path+".type", "action %q: unknown action type %q (available: %v)",
				a.ID, a.Type, opts.Registry.Types()))
		} else if _, err := def.New(asText(a.With, opts.Registry, a.Type)); err != nil {
			errs = append(errs, w.ErrorAt(path+".with", "action %q (%s): %v", a.ID, a.Type, err))
		}
	}

	linkRoots, _ := opts.roots()
	for i, l := range w.Links {
		if l.Disabled {
			continue
		}
		if kind, _ := l.Condition(); kind == model.OnExpression {
			if err := expr.Check(l.When, linkRoots); err != nil {
				errs = append(errs, w.ErrorAt(fmt.Sprintf("$.links[%d].when", i), "link #%d: %v", i+1, err))
			}
		}
		r.out[l.From] = append(r.out[l.From], i)
		if !l.Loop {
			r.in[l.To] = append(r.in[l.To], i)
		}
	}
	if r.start == "" {
		errs = append(errs, w.ErrorAt("$.actions", "workflow has no start action"))
	}
	if err := errs.Err(); err != nil {
		return nil, err
	}
	return r, nil
}

// Check returns the problems Prepare finds – unknown action types, malformed
// configurations, unsupported features – without preparing a run. It is used by
// "runnel validate" and the editor's validation, so that they report what a run
// would reject. The workflow must have been validated without errors.
func Check(w *model.Workflow, opts Options) model.Errors {
	_, err := Prepare(w, opts)
	if err == nil {
		return nil
	}
	if diags, ok := errors.AsType[model.Errors](err); ok {
		return diags
	}
	return model.Errors{w.ErrorAt("$", "%v", err)}
}

// Run executes the workflow and returns when it has finished.
func (r *Runner) Run(ctx context.Context) Result {
	if r.opts.Plugins != nil {
		defer r.opts.Plugins.Close() // the processes of the plugins end with the run
	}
	ctx = paths.WithBase(ctx, r.opts.BaseDir)
	now := r.opts.Now
	started := now()
	runID := r.opts.RunID
	if runID == "" {
		runID = NewRunID(started)
	}
	r.emit(Event{Time: started, Kind: RunStarted, RunID: runID, Message: r.w.Name})
	log := func(level slog.Level, msg string) {
		r.emit(Event{Time: now(), Kind: Log, RunID: runID, Level: level, Message: msg})
	}
	if r.opts.Start != nil {
		r.opts.Start(log)
	}

	runCtx, cancel := ctx, context.CancelFunc(func() {})
	timeout, _ := r.w.Settings.Timeout.Value()
	if timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, timeout)
	}
	var status Status
	rc, err := r.newRunContext(runCtx, runID, started)
	if err != nil {
		status = Failed
	} else {
		if rec := r.opts.Steps; rec != nil {
			rec.Start(rc.vars, rc.params, maps.Clone(rc.run))
		}
		status, err = newScheduler(runCtx, r, runID, rc).run()
	}
	cancel()
	// A cancellation or timeout that only happened after the run had succeeded does not count.
	switch {
	case status == Succeeded:
	case ctx.Err() != nil:
		status, err = Cancelled, fmt.Errorf("run cancelled: %w", context.Cause(ctx))
	case timeout > 0 && errors.Is(runCtx.Err(), context.DeadlineExceeded):
		status, err = Failed, fmt.Errorf("workflow timed out after %s", timeout)
	}

	var outputs map[string]any
	if status == Succeeded {
		if outputs, err = r.outputs(ctx, rc); err != nil {
			status = Failed
		}
	}
	if status == Succeeded && r.opts.Finish != nil {
		if err = r.opts.Finish(ctx, log); err != nil {
			status, outputs = Failed, nil
		}
	}

	m := r.opts.Mask
	res := Result{RunID: runID, Status: status, Err: m.Error(err), Duration: now().Sub(started), Outputs: m.Map(outputs)}
	r.emit(Event{Time: now(), Kind: RunFinished, RunID: runID, Status: status, Err: res.Err,
		Duration: res.Duration, Outputs: res.Outputs})
	return res
}

// outputs evaluates the workflow outputs after a successful run, with the results of
// all actions (results) available to expressions.
func (r *Runner) outputs(ctx context.Context, rc *runContext) (map[string]any, error) {
	if call := r.opts.Call; call != nil {
		return r.callOutputs(ctx, rc, call)
	}
	if len(r.w.Outputs) == 0 {
		return nil, nil
	}
	values := rc.values(nil)
	out := make(map[string]any, len(r.w.Outputs))
	for _, o := range r.w.Outputs {
		v, err := r.evalText(ctx, o.Value, rc.scope, values)
		if err != nil {
			return nil, fmt.Errorf("output %q: %w", o.Name, err)
		}
		text, ok := v.(string)
		if !ok {
			text = expr.Format(v)
		}
		if out[o.Name], err = o.Type.Parse(text); err != nil {
			return nil, fmt.Errorf("output %q: %w", o.Name, err)
		}
	}
	return out, nil
}

// callOutputs evaluates the outputs of a composite action, keeping the type of a value
// that is one expression; the composite action checks the types.
func (r *Runner) callOutputs(ctx context.Context, rc *runContext, call *Call) (map[string]any, error) {
	values := rc.values(nil)
	out := make(map[string]any, len(call.Outputs))
	for name, text := range call.Outputs {
		v, err := r.evalText(ctx, text, nil, values)
		if err != nil {
			return nil, fmt.Errorf("output %q: %w", name, err)
		}
		out[name] = v
	}
	return out, nil
}

// executeAction runs an action including retries and per-attempt timeouts, once or for
// each entry of forEach. values is the context of its expressions (ADR 0006).
// trace receives the data of the execution; nil: none.
func (r *Runner) executeAction(ctx context.Context, runID string, a *model.Action, scope *vars.Scope, values map[string]any, trace StepTrace) (action.Result, error) {
	if a.ForEach != "" {
		return r.executeForEach(ctx, runID, a, scope, values, trace)
	}
	return r.executeWithRetry(ctx, runID, a, scope, values, "", 0, trace)
}

// executeWithRetry runs an action including retries and per-attempt timeouts. prefix
// starts its log messages, e.g. "[2/5] " for an entry of forEach, whose number is entry
// (0 without forEach).
func (r *Runner) executeWithRetry(ctx context.Context, runID string, a *model.Action, scope *vars.Scope, values map[string]any, prefix string, entry int, trace StepTrace) (action.Result, error) {
	attempts := 1
	var retry model.Retry
	if a.Retry != nil {
		retry = *a.Retry
		attempts = max(retry.Attempts, 1)
	}
	if trace != nil || ctx.Value(callStepsKey{}) != nil { // not for the actions of a called workflow
		ctx = withCallSteps(ctx, trace, entry)
	}
	for attempt := 1; ; attempt++ {
		res, with, err := r.attempt(ctx, runID, a, scope, values, prefix)
		if trace != nil {
			trace.Attempt(entry, values["row"], attempt, with, res, err)
		}
		if err == nil || attempt >= attempts || ctx.Err() != nil {
			return res, err
		}
		wait := retry.Wait(attempt + 1)
		r.log(runID, a, slog.LevelWarn, fmt.Sprintf("%sattempt %d of %d failed: %v; retrying in %s", prefix, attempt, attempts, err, wait))
		if !sleep(ctx, wait) {
			return res, err
		}
	}
}

// attempt runs an action once: resolves variables, creates and executes it within its
// timeout. It also returns the configuration as it reached the action.
func (r *Runner) attempt(ctx context.Context, runID string, a *model.Action, scope *vars.Scope, values map[string]any, prefix string) (action.Result, map[string]any, error) {
	timeout, _ := a.Timeout.Value()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeoutCause(ctx, timeout, errActionTimeout)
		defer cancel()
	}

	with, err := r.evalWith(ctx, a, scope, values)
	if err != nil {
		return action.Result{}, nil, err
	}
	def, _ := r.opts.Registry.Lookup(a.Type)
	act, err := def.New(with)
	if err != nil {
		return action.Result{}, with, err
	}
	ec := &action.ExecContext{
		RunID:      runID,
		ActionID:   a.ID,
		Log:        func(level slog.Level, msg string) { r.log(runID, a, level, prefix+msg) },
		Respond:    r.opts.Respond,
		Connection: r.opts.Connections,
		Plugins:    r.opts.Plugins,
		State:      r.opts.State,
	}
	ec.Run, _ = values["run"].(map[string]any)
	if m, _ := r.deferred.Load(a.Type); m != nil && m.(map[string]bool) != nil {
		// Only types with fields they evaluate themselves (S133a; found by evalWith).
		ec.Eval = func(ctx context.Context, text string, extra map[string]any) (any, error) {
			v := values
			if len(extra) > 0 {
				v = maps.Clone(values)
				maps.Copy(v, extra)
			}
			return r.evalText(ctx, text, scope, v)
		}
	}
	if r.opts.Workflows != nil {
		ec.RunWorkflow = func(ctx context.Context, name string, params map[string]string) (map[string]any, error) {
			return r.opts.Workflows(ctx, action.WorkflowCall{Name: name, Params: params, Log: ec.Log})
		}
	}
	if r.opts.Pipelines != nil {
		ec.RunPipeline = func(ctx context.Context, name string, params map[string]string, rows []map[string]any) (map[string]any, error) {
			return r.opts.Pipelines(ctx, action.PipelineCall{WorkflowCall: action.WorkflowCall{Name: name, Params: params, Log: ec.Log}, Rows: rows})
		}
	}

	res, err := act.Execute(ctx, ec)
	if err != nil && errors.Is(context.Cause(ctx), errActionTimeout) {
		err = fmt.Errorf("timed out after %s", timeout)
	}
	return res, with, err
}

// errActionTimeout marks the cancellation of an action by its own timeout.
var errActionTimeout = errors.New("action timeout")

// sleep waits for d or until ctx is done; it reports whether the full time passed.
func sleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func (r *Runner) log(runID string, a *model.Action, level slog.Level, msg string) {
	r.emit(Event{Time: r.opts.Now(), Kind: Log, RunID: runID, ActionID: a.ID, ActionType: a.Type, Level: level, Message: msg})
}

// emit passes an event to the observer. Events come from the scheduler and from
// running actions (log messages); the observer is called by one goroutine at a time.
func (r *Runner) emit(e Event) {
	if m := r.opts.Mask; m != nil {
		e.Message, e.Err, e.Outputs = m.String(e.Message), m.Error(e.Err), m.Map(e.Outputs)
	}
	if r.opts.Observer != nil {
		r.emitMu.Lock()
		defer r.emitMu.Unlock()
		r.opts.Observer(e)
	}
}
