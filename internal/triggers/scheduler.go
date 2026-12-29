// Package triggers starts the runs of the triggers of a project: at the times of a
// cron schedule, at a fixed interval, for new files in a folder (files.go), for requests
// to its own HTTP listener (http.go, respond.go) and for new mails (mail.go). It reads the
// trigger files, works out when each is due and starts the target.
package triggers

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/model"
)

// PollInterval is how often the scheduler looks for changed trigger files.
var PollInterval = 5 * time.Second

// Options configure a Scheduler.
type Options struct {
	// Dir is the project directory.
	Dir string
	// Start starts a run of the trigger's target and returns its id and how to wait
	// for it.
	Start func(t *model.Trigger, r StartRequest) (Started, error)
	// Running reports whether a run is still running (for overlap: skip).
	Running func(runID string) bool
	// Log receives messages for the server log, e.g. started and skipped runs.
	Log func(msg string)
	// Warn receives problems for the server log: problems of trigger files, runs that
	// were not started, folders that cannot be read; defaults to Log.
	Warn func(msg string)
	// Now returns the current time; defaults to time.Now (tests use a simulated clock).
	Now func() time.Time
	// Listen is the address of the listener of http triggers (S38a), e.g.
	// 127.0.0.1:7301; it is opened once an http trigger is enabled. Empty: none.
	Listen string
	// TLS makes the listener serve HTTPS (S40a); nil: plain HTTP.
	TLS *tls.Config
	// LastRun returns the start of the last run of a trigger in the run history, for
	// catchUp: latest (S37b); zero: none, or no history. nil: nothing is caught up.
	LastRun func(t *model.Trigger) (time.Time, error)
	// Secrets is the local secret store the triggers read their secrets from (token or
	// HMAC secret of http triggers, ADR 0022); nil: not available.
	Secrets model.LocalSecrets
	// Off loads and lists the triggers but starts no runs and opens no listener, e.g.
	// while another server or the Windows service runs them (runnel serve --no-triggers).
	Off bool
	// Environment is the environment of this server (--environment, ADR 0031): triggers
	// of another environment are loaded but not active, those without one run with it.
	// Empty: every trigger is active, those without one run with the default
	// environment of the project.
	Environment string
}

// Scheduler starts the runs of the triggers of a project. Times missed while the
// server was not running are caught up once at start for cron triggers with catchUp:
// latest (catchUp), otherwise not.
type Scheduler struct {
	opts Options

	mu       sync.Mutex
	entries  []*entry // in the order of the files
	problems model.Errors
	sig      string // state of the files the triggers were loaded from
	// states are the states of the triggers by name. They outlive a reload, also one
	// that leaves out a trigger because it or its target has errors for now.
	states map[string]*state
	// checked is when the problems were last looked at again (changed).
	checked time.Time
	// folder is the size of the project folder when it was last read; folderErr is set
	// when it has too many files (model.ErrTooManyEntries). folderWarned is when the
	// server log last got the warning (noteFolder).
	folder       model.FolderSize
	folderErr    error
	folderWarned time.Time
	// running is set while Run runs (GET /health, S43a).
	running atomic.Bool

	http httpTriggers

	// open opens the mailbox of a mail trigger (openMailbox; tests replace it). mails counts
	// the looks into mailboxes and the runs they wait for; see StopMails for the rest.
	open                func(ctx context.Context, t *model.Trigger) (mailbox, func(string) string, error)
	mails               sync.WaitGroup
	stopped, cancelling bool
}

// entry is a trigger as last loaded, with the state it shares with the entries of the
// same trigger before.
type entry struct {
	t *model.Trigger
	*state
	// inactive tells why the trigger starts no runs on this server (ADR 0031); empty:
	// it runs if it is enabled.
	inactive string
}

// state is what the server knows of a trigger beyond its file. Scheduler.mu protects it.
type state struct {
	next   time.Time
	last   *Fired
	active []string   // runs started by the trigger that may still run
	files  *watch     // file triggers
	mails  *mailWatch // mail triggers
	// of is the trigger next, files and mails were worked out for.
	of *model.Trigger
	// startMu makes counting the running runs and starting one atomic (http, after).
	startMu sync.Mutex
}

// runs reports whether the trigger starts runs on this server: enabled and active.
func (e *entry) runs() bool { return e.t.IsEnabled() && e.inactive == "" }

// InactiveReason tells why a trigger starts no runs on a server with the environment
// env (ADR 0031): it names another environment. Empty: it is active.
func InactiveReason(t *model.Trigger, env string) string {
	if env == "" || t.Environment == "" || t.Environment == env {
		return ""
	}
	return fmt.Sprintf("for environment %s; this server runs %s", t.Environment, env)
}

// StartRequest describes a start of a trigger's target.
type StartRequest struct {
	// Params are set in addition to those of the trigger: the path of a file (file),
	// the values of a request (http).
	Params map[string]string
	// Client is the address of the caller (http).
	Client string
	// Request is the request of the caller (http; request in expressions).
	Request map[string]any
	// Rows are the records of a JSON list in the body (http, pipelines: core.from-result).
	Rows []map[string]any
	// History tells which runs are kept: all, errors or none (http, S38b2).
	History string
	// CatchUp is the missed time of the schedule a run catches up (cron with catchUp:
	// latest, S37b); zero: a regular run.
	CatchUp time.Time
	// Respond answers the waiting caller (http with response: run; http.response).
	Respond action.Responder
	// Parent is the id of the run that started an after trigger (ADR 0035); empty for
	// other types and when that run did not start.
	Parent string
	// Chain names the runs of a chain of after triggers before the new run, the first
	// one first, e.g. ["workflow import", "pipeline load"] (after; MaxChain).
	Chain []string
	// Trigger is trigger in expressions, for the target and the params of the trigger: run,
	// the run that started an after trigger (ADR 0035), or mail (ADR 0037).
	Trigger map[string]any
	// Before is why the start before could not start a run; the same reason is not reported
	// again, neither in the log nor to an error workflow (mail).
	Before string
}

// Started is a run that Start has started.
type Started struct {
	// ID is the id of the run.
	ID string
	// Wait waits until the run has ended or ctx is done and returns its outcome, for the
	// default answer of http triggers with response: run; nil: no default answer. It
	// must find the run even when it has already ended and its history (errors, none)
	// dropped it, so it waits on the run itself, not on its id.
	Wait func(ctx context.Context) (Outcome, bool)
}

// Outcome is the state of a run when it has ended.
type Outcome struct {
	// Status is running (still running), succeeded, failed or cancelled.
	Status string
	// Body is the default answer of a succeeded run: the outputs of a workflow, the
	// counts of the transforms of a pipeline.
	Body any
	// Error is the reason of a failure.
	Error string
}

// Fired is what happened at the last due time of a trigger.
type Fired struct {
	Time  time.Time `json:"time"`
	RunID string    `json:"runId,omitempty"`
	// Files are the files the run was started for (file triggers).
	Files []string `json:"files,omitempty"`
	// Skipped is set when the previous run was still running (overlap: skip).
	Skipped bool   `json:"skipped,omitempty"`
	Error   string `json:"error,omitempty"`
	// CatchUp is the missed time the run caught up (catchUp: latest).
	CatchUp time.Time `json:"catchUp,omitzero"`
	// Parent is the run whose end started the run (after triggers, ADR 0035).
	Parent string `json:"parent,omitempty"`
}

// Info describes a trigger for the API and the command line.
type Info struct {
	Name string `json:"name"`
	File string `json:"file"`
	Type string `json:"type"`
	// Workflow or Pipeline is the name of what the trigger starts (ADR 0032), Target its
	// file relative to the project ("" if it was not found).
	Workflow string `json:"workflow,omitempty"`
	Pipeline string `json:"pipeline,omitempty"`
	Target   string `json:"target"`
	// Schedule tells when the trigger starts runs: the cron expression, "every 15m" or
	// "new *.csv in inbox".
	Schedule string `json:"schedule,omitempty"`
	Timezone string `json:"timezone,omitempty"`
	Enabled  bool   `json:"enabled"`
	// Inactive tells why the trigger starts no runs on this server (ADR 0031).
	Inactive string    `json:"inactive,omitempty"`
	Next     time.Time `json:"next,omitzero"`
	Last     *Fired    `json:"last,omitempty"`
	// After is the run an after trigger waits for (S74d), for the chains in the editor.
	After *AfterInfo `json:"after,omitempty"`
}

// AfterInfo describes the run an after trigger waits for: the workflow or pipeline by
// name and the states that start the trigger.
type AfterInfo struct {
	Workflow string   `json:"workflow,omitempty"`
	Pipeline string   `json:"pipeline,omitempty"`
	Status   []string `json:"status"`
}

// New creates a scheduler; call Reload before Tick, or Run.
func New(opts Options) *Scheduler {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Log == nil {
		opts.Log = func(string) {}
	}
	if opts.Warn == nil {
		opts.Warn = opts.Log
	}
	s := &Scheduler{opts: opts, states: map[string]*state{}}
	s.http.s = s
	s.open = s.openMailbox
	return s
}

// Reload reads the trigger files and the project again. Triggers with problems are not
// active; their problems are returned by Problems and logged. Triggers keep their last
// result and running runs; cron times are worked out anew from now, an unchanged
// interval keeps its next time and a file trigger watching the same files keeps the
// files it has processed. That also holds for a trigger that was left out in between
// because of problems, until its file is gone.
func (s *Scheduler) Reload() {
	blocks, err := model.ScanProject(s.opts.Dir)
	sig := signature(blocks, err)
	triggers, problems := load(s.opts.Dir, blocks, err, s.opts.Secrets, s.opts.Environment)
	now := s.opts.Now()

	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		names := blocks.Names(model.KindTrigger)
		maps.DeleteFunc(s.states, func(name string, _ *state) bool { return !slices.Contains(names, name) })
	}
	s.noteFolder(blocks, err, now)
	s.entries = nil
	for _, t := range triggers {
		s.entries = append(s.entries, s.reloadEntry(t, now))
	}
	s.problems, s.sig, s.checked = problems, sig, now
	for _, p := range problems {
		s.opts.Warn(p.Error())
	}
	s.warnNetwork()
	s.logReload(len(triggers), problems)
}

// reloadEntry returns the entry of a trigger read anew, with its state brought up to
// date. s.mu must be held.
func (s *Scheduler) reloadEntry(t *model.Trigger, now time.Time) *entry {
	st := s.states[t.Name]
	if st == nil {
		st = &state{}
		s.states[t.Name] = st
	}
	e := &entry{t: t, state: st, inactive: InactiveReason(t, s.opts.Environment)}
	prev := st.of
	st.of = t
	if t.Type != model.TriggerMail || st.mails != nil && !sameMailbox(prev, t) {
		st.mails = nil
	}
	if !e.runs() || s.opts.Off {
		// The mails of a disabled trigger are kept: those of running runs are still put away.
		st.next, st.files = time.Time{}, nil
		return e
	}
	switch {
	case t.Type == model.TriggerFile && st.files != nil && sameWatch(prev, t):
		return e
	case t.Type == model.TriggerInterval && !st.next.IsZero() && prev.Type == t.Type && prev.EveryValue() == t.EveryValue():
		return e
	case t.Type == model.TriggerMail:
		st.files, st.next = nil, now
		if st.mails == nil {
			st.mails = newMailWatch()
		}
		st.mails.checked = false
	case t.Type == model.TriggerFile:
		st.files, st.next = newWatch(t, s.opts.Dir), now
	default:
		st.files, st.next = nil, t.Next(now) // an interval runs first after one interval
	}
	return e
}

// warnNetwork warns of HTTP triggers without auth or with a short token when the
// listener is reachable from the network.
func (s *Scheduler) warnNetwork() {
	if s.opts.Listen == "" || s.opts.Off || s.local() {
		return
	}
	for _, e := range s.entries {
		if e.t.Type != model.TriggerHTTP || !e.runs() {
			continue
		}
		if e.t.AuthNone() {
			s.opts.Warn(fmt.Sprintf("trigger %q: auth: none on the network; anyone who reaches %s can start runs", e.t.Name, s.opts.Listen))
		} else if e.t.HasToken() {
			if tok, err := e.t.Token(); err == nil && shortToken(tok) {
				s.opts.Warn(fmt.Sprintf("trigger %q: %s", e.t.Name, shortTokenText))
			}
		}
	}
}

// logReload logs how many of the loaded triggers are active.
func (s *Scheduler) logReload(loaded int, problems model.Errors) {
	if s.opts.Off {
		s.opts.Log(fmt.Sprintf("triggers: off, %d loaded, none started", loaded))
		return
	}
	if loaded == 0 && len(problems) == 0 {
		return
	}
	active, inactive := 0, 0
	for _, e := range s.entries {
		switch {
		case e.runs():
			active++
		case e.inactive != "":
			inactive++
		}
	}
	msg := fmt.Sprintf("triggers: %d active, %d disabled, %d with problems", active, loaded-active-inactive, len(problemFiles(problems)))
	if s.opts.Environment != "" {
		msg += fmt.Sprintf(", %d for other environments (this server runs %s)", inactive, s.opts.Environment)
	}
	s.opts.Log(msg)
}

// Load reads the triggers of a project and checks them against the project; triggers
// with problems are left out and their problems returned. local is the store local,
// env the environment of the server (see CheckTrigger).
func Load(dir string, local model.LocalSecrets, env string) ([]*model.Trigger, model.Errors) {
	blocks, err := model.ScanProject(dir)
	return load(dir, blocks, err, local, env)
}

// load is Load with the building blocks of the project, or the error of looking for them.
func load(dir string, blocks *model.Blocks, err error, local model.LocalSecrets, env string) ([]*model.Trigger, model.Errors) {
	var problems model.Errors
	collect := func(err error) {
		if es, ok := errors.AsType[model.Errors](err); ok {
			problems = append(problems, es...)
		} else if err != nil {
			problems = append(problems, &model.Error{File: filepath.ToSlash(dir), Msg: err.Error()})
		}
	}
	if err != nil {
		collect(err)
		return nil, problems
	}
	p, err := blocks.LoadProject()
	collect(err)
	triggers, err := blocks.LoadTriggers()
	collect(err)
	var ok []*model.Trigger
	for _, t := range triggers {
		// Warnings (e.g. catchUp without history) are reported by validate; the
		// trigger stays active.
		if errs := CheckTrigger(t, p, blocks, local, env); errs.HasErrors() {
			problems = append(problems, errs...)
			continue
		}
		ok = append(ok, t)
	}
	if env == "" {
		var conflicts model.Errors
		ok, conflicts = routeConflicts(ok)
		problems = append(problems, conflicts...)
	}
	problems.Sort()
	return ok, problems
}

// routeConflicts leaves out http triggers of different environments whose routes
// overlap with an earlier one: allowed in the project (ADR 0031), but on a server
// without --environment both would be active. Other overlaps are errors of the
// trigger files already (model.LoadTriggers).
func routeConflicts(triggers []*model.Trigger) ([]*model.Trigger, model.Errors) {
	var errs model.Errors
	var http, out []*model.Trigger
	for _, t := range triggers {
		if t.Type == model.TriggerHTTP {
			if i := slices.IndexFunc(http, func(o *model.Trigger) bool {
				return t.Environment != "" && o.Environment != "" && t.Environment != o.Environment && model.RoutesOverlap(t, o)
			}); i >= 0 {
				errs = append(errs, t.ErrorAt("$.with.path", "route %s overlaps trigger %q of environment %s; start the server with --environment to run only the triggers of one environment",
					t.Describe(), http[i].Name, http[i].Environment))
				continue
			}
			http = append(http, t)
		}
		out = append(out, t)
	}
	return out, errs
}

func problemFiles(problems model.Errors) map[string]bool {
	files := map[string]bool{}
	for _, p := range problems {
		files[p.File] = true
	}
	return files
}

// Tick starts the runs of the triggers that are due at now and returns the next time
// a trigger is due (zero if none is).
func (s *Scheduler) Tick(now time.Time) time.Time {
	s.mu.Lock()
	var due []*entry
	for _, e := range s.entries {
		if !e.next.IsZero() && !e.next.After(now) {
			due = append(due, e)
		}
	}
	s.mu.Unlock()

	// Runs are started without holding the lock: starting reads files.
	for _, e := range due {
		s.fire(e, now)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	var next time.Time
	for _, e := range s.entries {
		if !e.next.IsZero() && (next.IsZero() || e.next.Before(next)) {
			next = e.next
		}
	}
	return next
}

func (s *Scheduler) fire(e *entry, now time.Time) {
	t := e.t
	s.mu.Lock()
	if t.Type == model.TriggerFile || t.Type == model.TriggerMail {
		e.next = now.Add(t.PollInterval())
	} else {
		e.next = t.Next(now) // a time missed while sleeping counts once
	}
	mails := e.mails
	s.mu.Unlock()
	switch t.Type {
	case model.TriggerFile:
		s.checkFolder(e, now)
		return
	case model.TriggerMail:
		if mails != nil {
			s.checkMail(t.Name, mails, false)
		}
		return
	}
	s.start(e, now, StartRequest{History: t.HistoryMode()}, nil)
}

// catchUp starts one run for the latest missed time of each cron trigger with catchUp:
// latest (S37b): a time of the schedule after the last run of the trigger in the run
// history and not older than catchUpWithin. Run calls it once after the first Reload;
// triggers that are reloaded later do not catch up.
func (s *Scheduler) catchUp(now time.Time) {
	if s.opts.LastRun == nil {
		return
	}
	s.mu.Lock()
	var todo []*entry
	for _, e := range s.entries {
		if e.t.Type == model.TriggerCron && e.runs() && e.t.CatchUpMode() == model.CatchUpLatest {
			todo = append(todo, e)
		}
	}
	s.mu.Unlock()
	for _, e := range todo {
		t := e.t
		if mode := t.HistoryMode(); mode != model.HistoryAll {
			s.opts.Warn(fmt.Sprintf("trigger %q: missed times are not caught up, history: %s does not keep every run", t.Name, mode))
			continue
		}
		last, err := s.opts.LastRun(t)
		switch {
		case err != nil:
			s.opts.Warn(fmt.Sprintf("trigger %q: missed times are not caught up, the run history cannot be read: %v", t.Name, err))
			continue
		case last.IsZero():
			s.opts.Log(fmt.Sprintf("trigger %q: no earlier run in the run history, nothing to catch up", t.Name))
			continue
		}
		if missed := latestMissed(t, last, now); !missed.IsZero() {
			s.start(e, now, StartRequest{History: t.HistoryMode(), CatchUp: missed}, nil)
		}
	}
}

// latestMissed returns the latest time of the schedule after last and not after now
// that is at most catchUpWithin old; zero if there is none.
func latestMissed(t *model.Trigger, last, now time.Time) time.Time {
	from := now.Add(-t.CatchUpWindow())
	if last.After(from) {
		from = last
	}
	var missed time.Time
	for at := t.Next(from); !at.IsZero() && !at.After(now); at = t.Next(at) {
		missed = at
	}
	return missed
}

// dropEnded removes the runs that have ended from e.active. Running is asked without
// holding s.mu, so that the scheduler never waits for the run store while holding its
// own lock (lock order: the scheduler does not call out while holding s.mu).
func (s *Scheduler) dropEnded(e *entry) {
	s.mu.Lock()
	ids := slices.Clone(e.active)
	s.mu.Unlock()
	ended := map[string]bool{}
	for _, id := range ids {
		if !s.opts.Running(id) {
			ended[id] = true
		}
	}
	if len(ended) == 0 {
		return
	}
	s.mu.Lock()
	e.active = slices.DeleteFunc(e.active, func(id string) bool { return ended[id] })
	s.mu.Unlock()
}

// start starts a run of the trigger unless overlap: skip prevents it; ok reports
// whether it was started. params are set in addition to those of the trigger; files
// are the files the run is for (file triggers). A file or mail trigger logs a skip or an
// error only once while it repeats at each check. catchUp is the missed time a run
// catches up; zero for a regular run.
func (s *Scheduler) start(e *entry, now time.Time, req StartRequest, files []string) (started Started, ok bool) {
	t := e.t
	catchUp := req.CatchUp
	s.dropEnded(e)
	s.mu.Lock()
	busy := len(e.active) > 0 && t.OverlapMode() == model.OverlapSkip
	var running string
	if busy {
		running = e.active[0]
	}
	repeat := func(f *Fired) bool {
		if req.Before != "" {
			return f.Error == req.Before
		}
		return (t.Type == model.TriggerFile || t.Type == model.TriggerMail) && f.RunID == "" && e.last != nil && e.last.RunID == "" &&
			e.last.Skipped == f.Skipped && e.last.Error == f.Error
	}
	s.mu.Unlock()

	f := &Fired{Time: now}
	what := t.TargetText()
	switch len(files) {
	case 0:
	case 1:
		what += " for " + filepath.Base(files[0])
	default:
		what += fmt.Sprintf(" for %d files", len(files))
	}
	if req.Parent != "" {
		what += " after run " + req.Parent
	}
	f.Files = files
	f.CatchUp = catchUp
	f.Parent = req.Parent
	if !catchUp.IsZero() {
		what += " to catch up " + catchUp.Format("2006-01-02 15:04 MST")
	}
	var msg string
	if busy {
		f.Skipped = true
		msg = fmt.Sprintf("trigger %q: skipped, the previous run %s is still running (overlap: skip)", t.Name, running)
	} else if run, err := s.opts.Start(t, req); err != nil {
		f.Error = err.Error()
		msg = fmt.Sprintf("trigger %q: %s was not started: %v", t.Name, what, err)
	} else {
		f.RunID, started = run.ID, run
		msg = fmt.Sprintf("trigger %q: started %s, run %s", t.Name, what, run.ID)
	}

	s.mu.Lock()
	quiet := repeat(f)
	e.last = f
	if f.RunID != "" {
		e.active = append(e.active, f.RunID)
	}
	s.mu.Unlock()
	switch {
	case quiet:
	case f.Error != "":
		s.opts.Warn(msg)
	default:
		s.opts.Log(msg)
	}
	return started, f.RunID != ""
}

// Run reloads the triggers and starts their runs until ctx is done. Changed trigger
// files (and project files) are picked up within PollInterval.
func (s *Scheduler) Run(ctx context.Context) {
	s.running.Store(true)
	defer s.running.Store(false)
	s.Reload()
	if s.opts.Off {
		s.watchFiles(ctx)
		return
	}
	s.catchUp(s.opts.Now())
	defer s.http.close()
	for {
		s.http.listen()
		now := s.opts.Now()
		next := s.Tick(now)
		wait := PollInterval
		if !next.IsZero() {
			wait = min(wait, max(next.Sub(s.opts.Now()), 0))
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		if s.changed() {
			s.Reload()
		}
	}
}

// changed reports whether the triggers must be loaded again: a file they depend on has
// changed or, while there are problems, one of them is gone or new. Problems often have
// their cause elsewhere, e.g. an error in the target or a secret that is not set yet.
func (s *Scheduler) changed() bool {
	blocks, err := model.ScanProject(s.opts.Dir)
	now := s.opts.Now()
	s.mu.Lock()
	s.noteFolder(blocks, err, now)
	changed := signature(blocks, err) != s.sig
	problems := slices.Clone(s.problems)
	again := len(problems) > 0 && now.Sub(s.checked) >= PollInterval
	if again {
		s.checked = now
	}
	s.mu.Unlock()
	if changed || !again {
		return changed
	}
	_, current := load(s.opts.Dir, blocks, err, s.opts.Secrets, s.opts.Environment)
	return current.Error() != problems.Error()
}

// folderWarnEvery is how often the server log repeats that the project folder is filling up.
const folderWarnEvery = 24 * time.Hour

// noteFolder keeps the size of the project folder for Folder and warns in the server log
// when it comes close to the limit, once a day. Too many files are a problem of the
// triggers (load), which the log already has. s.mu must be held.
func (s *Scheduler) noteFolder(blocks *model.Blocks, err error, now time.Time) {
	switch {
	case errors.Is(err, model.ErrTooManyEntries):
		s.folder, s.folderErr = model.FolderSize{}, err
	case err == nil:
		s.folder, s.folderErr = blocks.Size(), nil
	}
	if msg := s.folder.Warning(); msg != "" && (s.folderWarned.IsZero() || now.Sub(s.folderWarned) >= folderWarnEvery) {
		s.folderWarned = now
		s.opts.Warn(msg)
	}
}

// Folder returns the size of the project folder when it was last read (every PollInterval
// while the server runs), or the error that it has too many files.
func (s *Scheduler) Folder() (model.FolderSize, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.folder, s.folderErr
}

// watchFiles reloads changed trigger files until ctx is done, for the list of the
// triggers while they are off.
func (s *Scheduler) watchFiles(ctx context.Context) {
	t := time.NewTicker(PollInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if s.changed() {
			s.Reload()
		}
	}
}

// Off reports whether the scheduler starts no runs (Options.Off).
func (s *Scheduler) Off() bool { return s.opts.Off }

// Running reports whether Run is running, i.e. triggers start their runs.
func (s *Scheduler) Running() bool { return s.running.Load() }

// signature describes the state of the files triggers depend on: project.yaml, the
// environments and the trigger files anywhere in the project (ADR 0032), so that a
// trigger file added, changed, removed or moved is noticed. A project folder that cannot
// be walked (e.g. too many entries) gives the error, so that Reload reports it.
func signature(blocks *model.Blocks, err error) string {
	if err != nil {
		return err.Error()
	}
	// The targets by name (ADR 0032): a workflow or pipeline added, removed, renamed or
	// moved changes the file a trigger starts.
	return blocks.Stamp([]string{model.KindEnvironment, model.KindTrigger, model.KindAction}, []string{model.KindWorkflow, model.KindPipeline})
}

// List returns the triggers with their next time and last result.
func (s *Scheduler) List() []Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Info, 0, len(s.entries))
	for _, e := range s.entries {
		info := InfoOf(e.t, e.next, e.last)
		info.Inactive = e.inactive
		if rel, err := filepath.Rel(s.opts.Dir, e.t.File()); err == nil {
			info.File = filepath.ToSlash(rel)
		}
		out = append(out, info)
	}
	return out
}

// Environment returns the environment of this server (Options.Environment).
func (s *Scheduler) Environment() string { return s.opts.Environment }

// Problems returns the problems of the trigger files found by the last Reload.
func (s *Scheduler) Problems() model.Errors {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.problems)
}

// InfoOf describes a trigger.
func InfoOf(t *model.Trigger, next time.Time, last *Fired) Info {
	tz := t.With.Timezone
	if tz == "" && t.Type == model.TriggerCron {
		tz = "Local"
	}
	schedule := t.With.Schedule
	if t.Type != model.TriggerCron {
		schedule = t.Describe()
	}
	info := Info{Name: t.Name, File: filepath.ToSlash(t.File()), Type: t.Type, Workflow: t.Workflow, Pipeline: t.Pipeline, Target: t.TargetFile(), Schedule: schedule,
		Timezone: tz, Enabled: t.IsEnabled(), Next: next, Last: last}
	if t.Type == model.TriggerAfter {
		info.After = &AfterInfo{Workflow: t.With.Workflow, Pipeline: t.With.Pipeline, Status: t.AfterStatuses()}
	}
	return info
}
