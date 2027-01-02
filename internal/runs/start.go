package runs

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/runs/prepare"
	"github.com/runnelhq/runnel/internal/stepdata"
)

// ErrShutdown is returned by Start after Drain or Shutdown.
var ErrShutdown = errors.New("the server is shutting down")

// LimitError is returned by Start when a limit of runs at the same time is reached
// (settings.maxConcurrentRuns of the project or the workflow); the run is not started.
// A queue that starts it later is in the backlog.
type LimitError struct{ msg string }

func (e *LimitError) Error() string { return e.msg }

// limits are the limits of runs at the same time that apply to a start; 0: none.
type limits struct {
	project int // all runs of the server
	file    int // runs of the same file
}

func limitsOf(p *model.Project, perFile int) limits {
	l := limits{file: perFile}
	if p != nil {
		l.project = p.Settings.MaxConcurrentRuns
	}
	return l
}

// newID returns the id of a new run, or ErrShutdown when no runs are started anymore.
func (m *Manager) newID() (string, error) {
	if m.stopping() {
		return "", ErrShutdown
	}
	return workflow.NewRunID(time.Now()), nil
}

// Pending is a prepared run that has not started yet (PrepareRun, PreparePipelineRun);
// Launch starts it. In between, the caller can set up what the run's events need, e.g.
// the console log of runnel run, and choose its History.
type Pending struct {
	// History is all (default), errors or none: which ended runs are kept (S38b2, ADR 0026).
	History string
	// After is set for runs of the triggers of the server: when they end, they start the
	// after triggers that wait for them (ADR 0035, Manager.OnAfter). Runs of the editor
	// and error workflows start none.
	After bool
	// Chain names the runs of a chain of after triggers before this one, the first one
	// first (triggers.StartRequest.Chain).
	Chain   []string
	id      string
	run     Run
	env     *model.Environment
	steps   [][2]string
	lim     limits
	hash    string
	onError string
	start   func(context.Context)
	// e is the run's entry once Launch has registered it (WaitLaunched).
	e *entry
	// recorder keeps the data of the steps (Spec.StepData); nil: none.
	recorder *stepdata.Recorder
}

// ID returns the id of the run.
func (p *Pending) ID() string { return p.id }

// OnError returns the error workflow of the run (ADR 0027), relative to the project; empty: none.
func (p *Pending) OnError() string { return p.onError }

// Start prepares and starts a run in the background and returns its state. The spec's
// RunID is set by the manager; its Observer, if any, gets the events after the manager.
// Errors are those of Prepare.
func (m *Manager) Start(path string, spec prepare.Spec) (Run, *prepare.Prepared, error) {
	pend, p, err := m.PrepareRun(path, spec)
	if err != nil {
		return Run{}, p, err
	}
	run, err := m.Launch(pend)
	return run, p, err
}

// PrepareRun prepares a workflow run like Start, without starting it.
func (m *Manager) PrepareRun(path string, spec prepare.Spec) (*Pending, *prepare.Prepared, error) {
	id, err := m.newID()
	if err != nil {
		return nil, nil, err
	}
	spec.RunID, spec.State.Path = id, path
	observer := spec.Observer
	spec.Observer = func(e workflow.Event) {
		m.record(id, e)
		if observer != nil {
			observer(e)
		}
	}
	p, err := prepare.Prepare(spec)
	if err != nil {
		return nil, p, err
	}
	steps := make([][2]string, len(p.Workflow.Actions))
	for i, a := range p.Workflow.Actions {
		steps[i] = [2]string{a.ID, a.Type}
	}
	lim := limitsOf(p.Project, p.Workflow.Settings.MaxConcurrentRuns)
	if spec.Trigger == TriggerError {
		lim = limits{} // an error workflow can always report (ADR 0027)
	}
	return &Pending{History: spec.History, id: id, env: p.Env, steps: steps, hash: fileHash(spec.Data),
		run:      newRun(id, path, "workflow", p.Workflow.Name, spec.Start),
		lim:      lim,
		onError:  onErrorOf(spec.Trigger, spec.NoOnError, p.Project, p.Workflow.Settings.OnError, path),
		start:    func(ctx context.Context) { p.Runner.Run(ctx) },
		recorder: p.Steps}, p, nil
}

// PreparePipelineRun prepares a pipeline run for Launch, which starts it in the background
// (S25a3). Its transforms are reported as actions, with their counts when they have finished.
func (m *Manager) PreparePipelineRun(path string, spec prepare.PipelineSpec) (*Pending, *prepare.PreparedPipeline, error) {
	id, err := m.newID()
	if err != nil {
		return nil, nil, err
	}
	spec.RunID, spec.State.Path = id, path
	observer := spec.Observer
	spec.Observer = func(e pipeline.Event) {
		m.recordPipeline(id, e)
		if observer != nil {
			observer(e)
		}
	}
	p, err := prepare.Pipeline(spec)
	if err != nil {
		return nil, p, err
	}
	steps := make([][2]string, len(p.Pipeline.Transforms))
	for i, t := range p.Pipeline.Transforms {
		steps[i] = [2]string{t.ID, t.Type}
	}
	run := newRun(id, path, "pipeline", p.Pipeline.Name, spec.Start)
	run.LinkRows = make([]int64, len(p.Pipeline.Links))
	return &Pending{History: spec.History, id: id, env: p.Env, steps: steps, hash: fileHash(spec.Data), run: run,
		lim:     limitsOf(p.Project, 0),
		onError: onErrorOf(spec.Trigger, spec.NoOnError, p.Project, p.Pipeline.Settings.OnError, path),
		start:   func(ctx context.Context) { p.Runner.Run(ctx) }}, p, nil
}

// newRun is the state of a run of the file path before it starts; name is that of the
// workflow or pipeline.
func newRun(id, path, kind, name string, start prepare.Start) Run {
	return Run{ID: id, Path: path, Kind: kind, Name: name, Params: prepare.StartParams(start.TriggerParams, start.Params),
		Trigger: start.Trigger, Client: start.Client, Parent: start.Parent, CatchUp: timeOrNil(start.CatchUp)}
}

// Launch starts a prepared run in the background, unless a limit of runs at the same
// time is reached or the manager is shutting down.
func (m *Manager) Launch(p *Pending) (Run, error) {
	return m.add(p)
}

// add registers a prepared run with its steps (id and type of the actions or transforms)
// and runs it in the background, unless a limit of runs at the same time is reached.
func (m *Manager) add(p *Pending) (Run, error) {
	ctx, cancel := context.WithCancel(m.ctx)
	id, run := p.id, p.run
	run.Status, run.StartedAt = StatusRunning, time.Now()
	if p.env != nil {
		run.Environment = p.env.Name
	}
	e := &entry{run: run, byID: map[string]*ActionState{}, cancel: cancel, history: p.History, hash: p.hash, onError: p.onError,
		after: p.After, chain: p.Chain, done: make(chan struct{})}
	for _, st := range p.steps {
		s := &ActionState{ID: st[0], Type: st[1], Status: StatusPending}
		e.actions = append(e.actions, s)
		e.byID[st[0]] = s
	}
	m.mu.Lock()
	if m.draining || m.ctx.Err() != nil {
		m.mu.Unlock()
		cancel()
		return Run{}, ErrShutdown
	}
	if err := m.checkLimits(run.Path, p.lim); err != nil {
		m.mu.Unlock()
		cancel()
		return Run{}, err
	}
	m.runs[id] = e
	m.order = append(m.order, id)
	p.e = e
	if p.recorder != nil { // the data of the previous run of the editor is dropped
		m.steps, m.stepsRun = p.recorder, id
	}
	m.prune()
	if m.recording(e) {
		m.rec.send(recOp{kind: recRun, run: snapshot(e), hash: e.hash})
	}
	out := e.run
	out.LinkRows = slices.Clone(out.LinkRows) // the events change the entry's slice
	m.wg.Add(1)                               // before m.mu is free: Close waits for every run that was accepted
	m.mu.Unlock()

	go func() {
		defer m.wg.Done()
		defer cancel()
		p.start(ctx)
		m.mu.Lock()
		kept := m.ended(e)
		onEnd, run := m.onEnd, snapshot(e)
		onFailed, failed := m.onFailed, e.run.Status == workflow.Failed && e.onError != ""
		var f Failure
		if onFailed != nil && failed {
			f = FailureOf(detailOf(e), e.onError)
		}
		onAfter := m.onAfter
		var triggerRun map[string]any
		if !e.after {
			onAfter = nil
		} else if onAfter != nil {
			triggerRun = TriggerRunOf(Detail{Run: run, Actions: e.actions})
		}
		m.mu.Unlock()
		if onEnd != nil && kept {
			onEnd(run)
		}
		if onFailed != nil && failed {
			onFailed(f)
		}
		if onAfter != nil {
			onAfter(run, triggerRun, e.chain)
		}
	}()
	return out, nil
}

// checkLimits reports a LimitError if starting another run of path would exceed a
// limit. m.mu must be held.
func (m *Manager) checkLimits(path string, lim limits) error {
	all, same := 0, 0
	for _, e := range m.runs {
		if e.run.Status != StatusRunning || e.run.Trigger == TriggerError { // error workflows do not count (ADR 0027)
			continue
		}
		all++
		if e.run.Path == path {
			same++
		}
	}
	switch {
	case lim.file > 0 && same >= lim.file:
		return &LimitError{fmt.Sprintf("%s is already running %s (settings.maxConcurrentRuns: %d); try again when a run has ended",
			path, times(same), lim.file)}
	case lim.project > 0 && all >= lim.project:
		return &LimitError{fmt.Sprintf("%s already running in the project (settings.maxConcurrentRuns in %s: %d); try again when a run has ended",
			times(all), model.ProjectFile, lim.project)}
	}
	return nil
}

func times(n int) string {
	if n == 1 {
		return "1 run"
	}
	return fmt.Sprintf("%d runs", n)
}
