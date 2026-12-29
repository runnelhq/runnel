package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/history"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/runs"
	"github.com/runnelhq/runnel/internal/runs/prepare"
	"github.com/runnelhq/runnel/internal/server/editing"
	"github.com/runnelhq/runnel/internal/server/files"
	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/server/reply"
	"github.com/runnelhq/runnel/internal/state"
	"github.com/runnelhq/runnel/internal/stepdata"
	"github.com/runnelhq/runnel/internal/triggers"
)

// startRequest starts a run of a saved workflow or pipeline file, or the target of a
// saved trigger file with its environment and parameters ("Run target now", E20a).
type startRequest struct {
	Path        string            `json:"path,omitempty"`
	Trigger     string            `json:"trigger,omitempty"`
	Environment string            `json:"environment,omitempty"`
	Params      map[string]string `json:"params,omitempty"`
	// State is what the run does with the state of the project (ADR 0036): read (default),
	// save or empty.
	State string `json:"state,omitempty"`
}

func (s *Server) handleStartRun(w http.ResponseWriter, r *http.Request) {
	var req startRequest
	if !reply.Decode(w, r, &req, 1<<20) {
		return
	}
	st, ok := runStates[req.State]
	if !ok {
		reply.Error(w, http.StatusBadRequest, fmt.Sprintf("invalid state %q (expected read, save or empty)", req.State))
		return
	}
	// Runs of the editor and the API change the state of the project only on request (ADR
	// 0036) and start no error workflow, also not "Run target now" (ADR 0027).
	// The data of the steps is kept for the last run of a file (E23a), not of a trigger.
	opts := startOptions{env: req.Environment, params: req.Params, noOnError: true, state: st, stepData: true}
	if req.Trigger != "" {
		if req.Path != "" || req.Environment != "" || len(req.Params) > 0 || req.State != "" {
			reply.Error(w, http.StatusBadRequest, "a run of a trigger takes path, environment and params from the trigger and only reads the state")
			return
		}
		t, err := s.savedTrigger(req.Trigger)
		if diags := (model.Errors)(nil); errors.As(err, &diags) {
			reply.JSON(w, http.StatusUnprocessableEntity, editing.StartProblems{Error: "the trigger has problems; fix them first", ValidateResponse: s.editAPI.Response(diags)})
			return
		}
		if err != nil {
			reply.Err(w, err)
			return
		}
		req.Path = t.TargetFile()
		// Without a run that started it, trigger is nil (ADR 0035).
		given, err := triggers.ExprParams(r.Context(), t, nil)
		if err != nil {
			reply.Error(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		opts = startOptions{env: t.Environment, params: given, triggerParams: triggers.TriggerParams(t), trigger: t.Type + ":" + t.Name, noOnError: true, state: st}
	}
	name, err := project.Path(req.Path)
	if err != nil {
		reply.Err(w, err)
		return
	}
	kind := files.Kind(name)
	if kind != "workflow" && kind != "pipeline" {
		reply.Error(w, http.StatusBadRequest, "only workflow and pipeline files (*.workflow.yaml, *.pipeline.yaml) can be run")
		return
	}
	data, err := s.proj.ReadFile(name)
	if err != nil {
		reply.Err(w, err)
		return
	}
	run, _, err := s.startFile(name, data, opts)
	var diags model.Errors
	switch {
	case errors.As(err, &diags):
		reply.JSON(w, http.StatusUnprocessableEntity, editing.StartProblems{
			Error:            fmt.Sprintf("the %s cannot be started; fix the problems listed", kind),
			ValidateResponse: s.editAPI.Response(diags),
		})
	case errors.As(err, new(*runs.LimitError)):
		reply.Error(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, runs.ErrShutdown):
		reply.Error(w, http.StatusServiceUnavailable, err.Error())
	case err != nil:
		reply.Error(w, http.StatusBadRequest, err.Error())
	default:
		w.Header().Set("Location", APIPrefix+"/runs/"+run.ID)
		reply.JSON(w, http.StatusCreated, run)
	}
}

func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := history.Filter{Status: q.Get("status"), Path: q.Get("path"), Trigger: q.Get("trigger"), Parent: q.Get("parent"),
		Before: q.Get("before")}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > runs.MaxList {
			reply.Error(w, http.StatusBadRequest, fmt.Sprintf("invalid limit %q (expected 1–%d)", v, runs.MaxList))
			return
		}
		f.Limit = n
	}
	list, err := s.runs.Find(r.Context(), f)
	if err != nil {
		// The runs in memory are still shown; the details go to the server log.
		s.warn(fmt.Sprintf("cannot read the run history: %v", err))
	}
	reply.JSON(w, http.StatusOK, map[string][]runs.Run{"runs": list})
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	d, ok, err := s.runs.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		s.warn(fmt.Sprintf("cannot read the run history: %v", err))
		reply.Error(w, http.StatusInternalServerError, "the run history cannot be read; see the server log")
		return
	}
	if !ok {
		reply.Error(w, http.StatusNotFound, "run not found")
		return
	}
	reply.JSON(w, http.StatusOK, d)
}

// handleSteps lists the actions with data in the last run started in the editor (E23a).
func (s *Server) handleSteps(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	call, err := stepdata.ParseCall(r.URL.Query().Get("call"))
	if err != nil {
		reply.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	list, err := s.runs.Steps(id, call...)
	if err != nil {
		reply.Error(w, http.StatusNotFound, err.Error())
		return
	}
	reply.JSON(w, http.StatusOK, map[string]any{"runId": id, "steps": list})
}

// handleLinks lists the links with their result in the last run started in the editor
// (E23d1): followed or not, why, and the values of the conditions.
func (s *Server) handleLinks(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	list, err := s.runs.Links(id)
	if err != nil {
		reply.Error(w, http.StatusNotFound, err.Error())
		return
	}
	reply.JSON(w, http.StatusOK, map[string]any{"runId": id, "links": list})
}

// handleStep returns the input and output of an action in the last run started in the
// editor (E23a): ?run= chooses the execution (loops, join each), ?entry= an entry of
// forEach, ?call= a call of a composite action the action is inside of (E44b4a).
func (s *Server) handleStep(w http.ResponseWriter, r *http.Request) {
	var n [2]int
	for i, name := range []string{"run", "entry"} {
		v := r.URL.Query().Get(name)
		if v == "" {
			continue
		}
		x, err := strconv.Atoi(v)
		if err != nil || x < 1 {
			reply.Error(w, http.StatusBadRequest, fmt.Sprintf("invalid %s %q (expected a number from 1)", name, v))
			return
		}
		n[i] = x
	}
	call, err := stepdata.ParseCall(r.URL.Query().Get("call"))
	if err != nil {
		reply.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	d, err := s.runs.StepData(r.PathValue("id"), r.PathValue("action"), n[0], n[1], call...)
	if err != nil {
		reply.Error(w, http.StatusNotFound, err.Error())
		return
	}
	reply.JSON(w, http.StatusOK, d)
}

func (s *Server) handleCancelRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	found, running := s.runs.Cancel(id)
	switch {
	case !found:
		reply.Error(w, http.StatusNotFound, "run not found")
	case !running:
		reply.Error(w, http.StatusConflict, "run has already finished")
	default:
		reply.JSON(w, http.StatusAccepted, map[string]string{"id": id, "status": "cancelling"})
	}
}

// pingInterval keeps idle event streams open through proxies and detects closed clients
// (a variable for tests).
var pingInterval = 15 * time.Second

// handleEvents streams run events as server-sent events. Each event has its sequence
// number as id; a client that reconnects with Last-Event-ID (or ?since=) receives the
// events it missed. If they are no longer available, or the id is one this server never
// sent (a client from before a restart), it receives a "reset" event and should reload
// the runs. Without either, only new events are sent. ?run= limits the stream to one run.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	last := s.runs.LastSeq()
	since := last
	// The browser reconnects to the same address with Last-Event-ID: the header wins over
	// ?since=, which only applies to the first connection (else the events come twice).
	for _, v := range []string{r.URL.Query().Get("since"), r.Header.Get("Last-Event-ID")} {
		if v == "" {
			continue
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			reply.Error(w, http.StatusBadRequest, fmt.Sprintf("invalid event id %q", v))
			return
		}
		since = n
	}
	stale := since > last
	if stale {
		since = last
	}
	runFilter := r.URL.Query().Get("run")

	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if _, err := fmt.Fprint(w, "retry: 3000\n\n"); err != nil {
		return
	}

	ping := time.NewTicker(pingInterval)
	defer ping.Stop()
	for {
		events, complete, wake := s.runs.EventsSince(since)
		if !complete || stale {
			stale = false
			if _, err := fmt.Fprint(w, "event: reset\ndata: {}\n\n"); err != nil {
				return
			}
		}
		for _, ev := range events {
			since = ev.Seq
			if runFilter != "" && ev.RunID != runFilter {
				continue
			}
			data, err := json.Marshal(ev)
			if err != nil {
				return
			}
			if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.Seq, ev.Kind, data); err != nil {
				return
			}
		}
		if err := rc.Flush(); err != nil || !s.waitEvents(w, rc, r, wake, ping) {
			s.runs.StopWaiting(wake)
			return
		}
	}
}

// waitEvents waits for wake, writing a ping meanwhile; false when the stream ends. The
// pings wait on the same channel: a new one per ping would pile up while no run starts.
func (s *Server) waitEvents(w http.ResponseWriter, rc *http.ResponseController, r *http.Request, wake <-chan struct{}, ping *time.Ticker) bool {
	for {
		select {
		case <-wake:
			return true
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return false
			}
			if err := rc.Flush(); err != nil {
				return false
			}
		case <-r.Context().Done():
			return false
		case <-s.stop:
			return false
		}
	}
}

// savedTrigger reads a saved trigger file for "Run target now"; a trigger with problems
// is refused with them (422 like a workflow with problems).
func (s *Server) savedTrigger(path string) (*model.Trigger, error) {
	name, err := project.Path(path)
	if err != nil {
		return nil, err
	}
	if files.Kind(name) != "trigger" {
		return nil, reply.Errorf(http.StatusBadRequest, "trigger must be a trigger file (*"+model.TriggerEnding+")")
	}
	data, err := s.proj.ReadFile(name)
	if err != nil {
		return nil, err
	}
	t, err := model.ParseTrigger(name, data)
	if err != nil {
		return nil, err
	}
	if _, err := s.triggerTarget(t); err != nil {
		return nil, err
	}
	return t, nil
}

// triggerTarget returns the file of the workflow or pipeline a trigger starts, relative
// to the project: found when the trigger was loaded, else looked up now (ADR 0032). A
// name not found is a problem of the trigger file (model.Errors).
func (s *Server) triggerTarget(t *model.Trigger) (string, error) {
	if f := t.TargetFile(); f != "" {
		return f, nil
	}
	blocks, err := model.ScanProject(s.proj.Dir)
	if err != nil {
		return "", err
	}
	if _, err := t.ResolveTarget(blocks); err != nil {
		if located, ok := errors.AsType[*model.Error](err); ok {
			return "", model.Errors{located}
		}
		return "", err
	}
	return t.TargetFile(), nil
}

// startTrigger starts a run of a trigger's target (the saved file), with its
// environment and parameters (S37); extra are set by the trigger itself, e.g. the
// path of a new file (S38).
func (s *Server) startTrigger(t *model.Trigger, r triggers.StartRequest) (triggers.Started, error) {
	name, err := s.triggerTarget(t)
	if err != nil {
		return triggers.Started{}, err
	}
	data, err := s.proj.ReadFile(name)
	if err != nil {
		return triggers.Started{}, err
	}
	fixed := triggers.TriggerParams(t)
	params := givenParams(fixed, r.Params)
	rows, err := prepare.Records(r.Rows)
	if err != nil {
		return triggers.Started{}, err
	}
	trigger := t.Type + ":" + t.Name
	// Expressions in the params of the trigger, e.g. trigger.run or trigger.mail. An error
	// counts as a run that did not start.
	evaluated, err := triggers.ExprParams(context.Background(), t, r.Trigger)
	for k, v := range evaluated {
		if params == nil {
			params = map[string]string{}
		}
		params[k] = v
	}
	var run runs.Run
	var pend *runs.Pending
	if err == nil {
		run, pend, err = s.startFile(name, data, startOptions{env: t.Environment, params: params, triggerParams: fixed, trigger: trigger,
			client: r.Client, request: r.Request, respond: r.Respond, history: r.History, rows: rows, catchUp: r.CatchUp,
			parent: r.Parent, after: true, chain: r.Chain, triggerData: r.Trigger})
	}
	// A run that fails before it starts (e.g. a missing secret) is reported too (ADR 0027)
	// and starts the after triggers that wait for failed runs (ADR 0035).
	again := err != nil && err.Error() == r.Before // reported already
	f, ok := runs.StartFailure(s.proj.Dir, name, data, trigger, t.Environment, false, err)
	if ok && !again {
		s.onError.Add(f)
	}
	if f.Run.Path != "" && !again {
		// In its own goroutine: the scheduler may be starting this trigger.
		go s.triggers.RunEnded(triggers.Ended{Path: name, Kind: f.Run.Kind, Name: f.Run.Name, Status: string(workflow.Failed), Chain: r.Chain,
			Data: f.TriggerRun()})
	}
	if err != nil {
		return triggers.Started{}, err
	}
	return triggers.Started{ID: run.ID, Wait: func(ctx context.Context) (triggers.Outcome, bool) { return s.waitRun(ctx, pend) }}, nil
}

// givenParams returns the values a trigger sets, e.g. from a request or the path of a
// file: data, unlike fixed, the params of the trigger file (written by the author, ${…}
// in them is resolved; K22). A trigger passes the fixed values on (http); those stay
// fixed, other given values take precedence.
func givenParams(fixed, given map[string]string) map[string]string {
	var out map[string]string
	for k, v := range given {
		if f, ok := fixed[k]; ok && f == v {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[k] = v
	}
	return out
}

// runOnError runs the error workflow of a failed run and waits until it has ended (ADR
// 0027); problems go to the server log.
func (s *Server) runOnError(f runs.Failure) {
	rel, err := runs.ErrorWorkflowFile(s.proj.Dir, f.Workflow)
	var data []byte
	if err == nil {
		data, err = s.proj.ReadFile(rel)
	}
	if err == nil {
		spec := runs.ErrorSpec(f, s.proj.Dir, rel, filepath.Join(s.proj.Dir, filepath.FromSlash(rel)), data)
		spec.Registry, spec.Transforms, spec.Secrets, spec.State = s.registry, s.transforms, s.secrets, s.state(state.Config{})
		var run runs.Run
		if run, _, err = s.runs.Start(rel, spec); err == nil {
			s.info(fmt.Sprintf("on error: started %s for %s, run %s", f.Workflow, f.Describe(), run.ID))
			d, _ := s.runs.Wait(context.Background(), run.ID)
			if d.Status != workflow.Succeeded {
				s.warn(fmt.Sprintf("on error: %s (run %s) %s: %s", f.Workflow, run.ID, d.Status, d.Error))
			}
			return
		}
	}
	s.warn(fmt.Sprintf("on error: %s could not be started for %s: %v", f.Workflow, f.Describe(), err))
}

// editorRun is why runs of the editor and the API do not change the state (ADR 0036).
const editorRun = "run from the editor"

// runStates are the choices of a run of the editor or the API for the state (S104c1).
var runStates = map[string]state.Config{
	"":      {NoSave: editorRun},
	"read":  {NoSave: editorRun},
	"save":  {},
	"empty": {NoSave: "run with an empty state", Empty: true},
}

// state says where the state of the project is, for what a run does with it.
func (s *Server) state(c state.Config) state.Config {
	c.Dir = s.stateDir
	return c
}

// startOptions describe a start of a saved file, from the API or a trigger.
type startOptions struct {
	env, trigger, client, history string
	// noOnError: no error workflow when the run fails (runs of the editor, ADR 0027).
	noOnError bool
	// state is what the run does with the state of the project (ADR 0036), without its
	// folder; the zero value reads and stores it.
	state state.Config
	// stepData keeps the input and output of each step of a workflow (runs of the editor, E23a).
	stepData bool
	params   map[string]string
	// triggerParams are the params of a trigger file (prepare.Spec.TriggerParams).
	triggerParams map[string]string
	request       map[string]any  // workflows (http triggers)
	rows          []record.Record // pipelines (JSON list of an http request)
	respond       action.Responder
	catchUp       time.Time // the missed time a cron run catches up (S37b)
	// parent is the run that started an after trigger (ADR 0035).
	parent string
	// after: the run starts the after triggers that wait for it when it ends, chain names
	// the runs of a chain of after triggers before it (runs of triggers, ADR 0035).
	after bool
	chain []string
	// triggerData is trigger in expressions (prepare.Spec.TriggerData).
	triggerData map[string]any
}

// startFile starts a run of the saved workflow or pipeline name of the project. The
// pending run is the handle to wait for it (runs.Manager.WaitLaunched).
func (s *Server) startFile(name string, data []byte, o startOptions) (runs.Run, *runs.Pending, error) {
	var pend *runs.Pending
	var err error
	if o.env == "" {
		o.env = s.proj.Environment // ADR 0031
	}
	if files.Kind(name) == "pipeline" {
		pend, _, err = s.runs.PreparePipelineRun(name, prepare.PipelineSpec{Name: name, Data: data, ProjectDir: s.proj.Dir,
			Env: o.env, Params: o.params, TriggerParams: o.triggerParams, Registry: s.transforms, Actions: s.registry, Trigger: o.trigger, Client: o.client,
			Rows: o.rows, Respond: o.respond, History: o.history, NoOnError: o.noOnError, CatchUp: o.catchUp, Secrets: s.secrets, State: s.state(o.state), Parent: o.parent, TriggerData: o.triggerData})
	} else {
		pend, _, err = s.runs.PrepareRun(name, prepare.Spec{Name: name, File: filepath.Join(s.proj.Dir, filepath.FromSlash(name)), Data: data,
			ProjectDir: s.proj.Dir, Env: o.env, Params: o.params, TriggerParams: o.triggerParams, Registry: s.registry, Transforms: s.transforms, Trigger: o.trigger,
			Client: o.client, Request: o.request, Respond: o.respond, History: o.history, NoOnError: o.noOnError,
			StepData: o.stepData, CatchUp: o.catchUp, Secrets: s.secrets, State: s.state(o.state), Parent: o.parent, TriggerData: o.triggerData})
	}
	if err != nil {
		return runs.Run{}, nil, err
	}
	pend.After, pend.Chain = o.after, o.chain
	run, err := s.runs.Launch(pend)
	if err != nil {
		return runs.Run{}, nil, err
	}
	return run, pend, nil
}

// waitRun waits until the run of pend has ended (or ctx is done) for the default answer
// of an http trigger with response: run (S38b1): the outputs of a workflow, the counts of
// the transforms of a pipeline. It waits on the launched run, not on its id: with
// history errors or none, a run that ends at once is no longer found by its id.
func (s *Server) waitRun(ctx context.Context, pend *runs.Pending) (triggers.Outcome, bool) {
	d, ok := s.runs.WaitLaunched(ctx, pend)
	if !ok {
		return triggers.Outcome{}, false
	}
	out := triggers.Outcome{Status: string(d.Status), Error: d.Error}
	if d.Kind == "pipeline" {
		counts := map[string]any{}
		for _, a := range d.Actions {
			if a.Counts != nil {
				counts[a.ID] = a.Counts
			}
		}
		out.Body = map[string]any{"transforms": counts}
	} else if d.Outputs != nil {
		out.Body = d.Outputs
	}
	return out, true
}

// running reports whether a run is still running.
func (s *Server) running(id string) bool {
	return s.runs.IsRunning(id)
}

// triggersResponse lists the triggers of the project and the problems of trigger files.
type triggersResponse struct {
	Triggers []triggers.Info `json:"triggers"`
	// HTTP is the address of the listener of http triggers, once it is open (S38a).
	HTTP string `json:"http,omitempty"`
	// Off: the server loads the triggers but starts no runs (runnel serve --no-triggers, E37).
	Off bool `json:"off,omitempty"`
	// Environment is the environment of the server (--environment, ADR 0031).
	Environment string            `json:"environment,omitempty"`
	Problems    []project.Problem `json:"problems"`
}

func (s *Server) handleTriggers(w http.ResponseWriter, _ *http.Request) {
	reply.JSON(w, http.StatusOK, triggersResponse{Triggers: s.triggers.List(), HTTP: s.triggers.HTTPAddress(), Off: s.triggers.Off(),
		Environment: s.proj.Environment, Problems: s.editAPI.Response(s.triggers.Problems()).Problems})
}
