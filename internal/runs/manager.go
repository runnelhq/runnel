// Package runs keeps track of the runs of a server and of "runnel run": starting them
// with limits, their events, the history, metrics and the queue of error workflows.
// The runs are prepared by the package prepare.
package runs

import (
	"context"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/history"
	"github.com/runnelhq/runnel/internal/stepdata"
	"github.com/runnelhq/runnel/internal/transform"
)

// Limits of the in-memory history. The SQLite history (roadmap S26) replaces it.
const (
	// MaxRuns is the number of runs kept; the oldest finished runs are dropped first.
	MaxRuns = 100
	// MaxHTTPRuns is the number of runs of http triggers kept besides them (S38b2), so
	// that many requests do not push out the runs started in the editor or by schedule.
	MaxHTTPRuns = 100
	// MaxLogLines is the number of log lines kept per run.
	MaxLogLines = 5000
	// MaxEvents is the number of events kept for clients that reconnect.
	MaxEvents = 2000
)

// States while a run or action is active; the final states are those of workflow.Status.
const (
	StatusRunning workflow.Status = "running"
	// StatusPending: the action has not started (yet).
	StatusPending workflow.Status = "pending"
)

// Run is the state of a run as shown by the API.
type Run struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	// Kind is "workflow" or "pipeline" (S25a3).
	Kind string `json:"kind"`
	// Name is the name of the workflow or pipeline.
	Name string `json:"name"`
	// Trigger names what started the run, e.g. "cron:nightly" (S37); empty: by hand.
	Trigger string `json:"trigger,omitempty"`
	// Client is the address of the caller of an http trigger (S38a).
	Client string `json:"client,omitempty"`
	// CatchUp is the missed time of a cron schedule the run catches up (catchUp:
	// latest, S37b).
	CatchUp *time.Time `json:"catchUp,omitempty"`
	// Parent is the run this one belongs to: for an error workflow (trigger error) the
	// failed run it reports (ADR 0027), for a run of an after trigger the run that
	// started it (ADR 0035).
	Parent      string            `json:"parent,omitempty"`
	Environment string            `json:"environment,omitempty"`
	Params      map[string]string `json:"params,omitempty"`
	Status      workflow.Status   `json:"status"`
	StartedAt   time.Time         `json:"startedAt"`
	FinishedAt  *time.Time        `json:"finishedAt,omitempty"`
	DurationMs  int64             `json:"durationMs"`
	Error       string            `json:"error,omitempty"`
	Outputs     map[string]any    `json:"outputs,omitempty"`
	// LinkRows are the records passed over each link of a pipeline, by link index;
	// a link counts once the transform before it has finished.
	LinkRows []int64 `json:"linkRows,omitempty"`
}

// Detail is a run with the state of its actions and its log.
type Detail struct {
	Run
	Actions []*ActionState `json:"actions"`
	Log     []LogLine      `json:"log"`
	// LogTruncated is set when older log lines were dropped (MaxLogLines).
	LogTruncated bool `json:"logTruncated,omitempty"`
}

// ActionState is the state of one action in a run.
type ActionState struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	Status     workflow.Status `json:"status"`
	StartedAt  *time.Time      `json:"startedAt,omitempty"`
	FinishedAt *time.Time      `json:"finishedAt,omitempty"`
	DurationMs int64           `json:"durationMs,omitempty"`
	Error      string          `json:"error,omitempty"`
	// Runs counts how often the action ran (loops, join: each).
	Runs int `json:"runs"`
	// Counts are the records a transform of a pipeline read, wrote and passed to its
	// error links; set when it has finished.
	Counts *pipeline.Counts `json:"counts,omitempty"`
	// Mapping is the run of the pipeline of a mapping (core.run-pipeline; S56c2): its
	// run id, status and counts.
	Mapping *transform.MappingRun `json:"mapping,omitempty"`
}

// LogLine is a message of the run log.
type LogLine struct {
	Time     time.Time `json:"time"`
	Level    string    `json:"level"`
	ActionID string    `json:"actionId,omitempty"`
	Message  string    `json:"message"`
}

// Event is a change of a run, as sent to clients (server-sent events).
type Event struct {
	Seq        int64              `json:"seq"`
	Kind       workflow.EventKind `json:"kind"`
	Time       time.Time          `json:"time"`
	RunID      string             `json:"runId"`
	ActionID   string             `json:"actionId,omitempty"`
	ActionType string             `json:"actionType,omitempty"`
	Level      string             `json:"level,omitempty"`
	Message    string             `json:"message,omitempty"`
	Status     workflow.Status    `json:"status,omitempty"`
	DurationMs int64              `json:"durationMs,omitempty"`
	Error      string             `json:"error,omitempty"`
	Outputs    map[string]any     `json:"outputs,omitempty"`
	// Counts and LinkRows: a transform of a pipeline has finished (action.finished).
	Counts   *pipeline.Counts `json:"counts,omitempty"`
	LinkRows map[int]int64    `json:"linkRows,omitempty"`
	// Mapping: a mapping has finished, with the run of its pipeline (S56c2).
	Mapping *transform.MappingRun `json:"mapping,omitempty"`
}

// Manager starts runs and keeps their state and events in memory.
type Manager struct {
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu     sync.Mutex
	runs   map[string]*entry
	order  []string // run ids, oldest first
	events []Event  // the last MaxEvents events
	seq    int64
	// waiters are the channels EventsSince handed out, closed by the next event.
	waiters map[<-chan struct{}]chan struct{}
	// draining is set by Drain: no new runs are started.
	draining bool
	// store and rec keep the runs in the history (ADR 0026); nil: only in memory.
	store *history.Store
	rec   *historyWriter
	// onEnd receives each run that ended and is kept (history), e.g. for the server log.
	onEnd func(Run)
	// onFailed receives each failed run with an error workflow (ADR 0027).
	onFailed func(Failure)
	// onAfter receives each ended run that starts after triggers (ADR 0035).
	onAfter func(Run, map[string]any, []string)
	// lastFailed is the last run that failed and byTrigger the status of the last ended
	// run of each trigger, since the start (GET /health, S43a).
	lastFailed *Run
	byTrigger  map[string]workflow.Status
	// metrics counts the ended runs (GET /metrics, S43b).
	metrics Metrics
	// steps holds the data of the steps of the last run started in the editor, the run
	// stepsRun (E23a); nil: none.
	steps    *stepdata.Recorder
	stepsRun string
}

type entry struct {
	run          Run
	actions      []*ActionState
	byID         map[string]*ActionState
	log          []LogLine
	logTruncated bool
	cancel       context.CancelFunc
	// history is all (default), errors (drop the run when it succeeded) or none (drop
	// it when it ends and publish no events), for runs of http triggers (S38b2).
	history string
	// done is closed when the run has ended (Wait).
	done chan struct{}
	// hash identifies the content of the file that runs; logSeq numbers the log lines
	// in the history.
	hash   string
	logSeq int64
	// onError is the error workflow of the run (ADR 0027); empty: none.
	onError string
	// after is set for runs that start after triggers when they end, chain names the
	// runs of a chain of after triggers before this one (ADR 0035; Pending.After).
	after bool
	chain []string
}

// NewManager creates a manager. Runs are cancelled by Shutdown.
func NewManager() *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{ctx: ctx, cancel: cancel, runs: map[string]*entry{}, waiters: map[<-chan struct{}]chan struct{}{}}
}

// SetHistory keeps the runs in a history (ADR 0026) besides memory: runs that are no
// longer in memory are read from it. Write errors go to warn (once until a write works
// again); runs are never held up by the history. Call it before the first run and
// CloseHistory after Shutdown.
func (m *Manager) SetHistory(store *history.Store, warn func(string)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.store, m.rec = store, newHistoryWriter(store, warn)
}

// OnEnd calls fn for each run that has ended and is kept by its history (all, or with
// errors only the failed ones), e.g. for a line in the server log (S71). Call it before
// the first run.
func (m *Manager) OnEnd(fn func(Run)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onEnd = fn
}

// OnFailed calls fn for each run that ended with status failed and has an error workflow
// (ADR 0027), whatever its history; fn must not block. Call it before the first run.
func (m *Manager) OnFailed(fn func(Failure)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onFailed = fn
}

// OnAfter calls fn for each ended run that starts after triggers (Pending.After, ADR
// 0035), whatever its history, with trigger.run for the runs it starts (TriggerRunOf)
// and the chain of the run (Pending.Chain). fn runs in the goroutine of the ended run,
// after its waiters were told. Call it before the first run.
func (m *Manager) OnAfter(fn func(r Run, triggerRun map[string]any, chain []string)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onAfter = fn
}

// CloseHistory writes what is queued for the history and stops writing to it. It does
// not close the store.
func (m *Manager) CloseHistory() {
	m.mu.Lock()
	rec := m.rec
	m.rec = nil
	m.mu.Unlock()
	if rec != nil {
		rec.close()
	}
}

// recording reports whether the runs of e go to the history. m.mu must be held.
func (m *Manager) recording(e *entry) bool {
	return m.rec != nil && e.history != HistoryNone
}

func (m *Manager) stopping() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.draining || m.ctx.Err() != nil
}

// Running returns the number of runs that are running.
func (m *Manager) Running() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, e := range m.runs {
		if e.run.Status == StatusRunning {
			n++
		}
	}
	return n
}

// Health summarizes the runs for GET /health (S43a), from memory only.
type Health struct {
	// Running is the number of running runs.
	Running int
	// LastFailed is the last run that failed since the start; nil: none.
	LastFailed *Run
	// Triggers is the status of the last ended run of each trigger ("cron:nightly").
	Triggers map[string]workflow.Status
	// HistoryError is the error of the last write to the run history; empty if it
	// worked or there is no history.
	HistoryError string
}

// Health returns the summary of the runs.
func (m *Manager) Health() Health {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := Health{LastFailed: m.lastFailed, Triggers: maps.Clone(m.byTrigger)}
	for _, e := range m.runs {
		if e.run.Status == StatusRunning {
			h.Running++
		}
	}
	if m.rec != nil {
		h.HistoryError = m.rec.lastError()
	}
	return h
}

// Drain stops starting runs (Start returns ErrShutdown) and waits until the running
// runs have ended or ctx is done; it does not cancel them. Shutdown cancels the rest.
func (m *Manager) Drain(ctx context.Context) error {
	m.mu.Lock()
	m.draining = true
	m.mu.Unlock()
	return m.wait(ctx)
}

func (m *Manager) wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Shutdown cancels all runs and waits until they have ended or ctx is done.
func (m *Manager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	m.steps = nil
	m.mu.Unlock()
	m.cancel()
	return m.wait(ctx)
}

func levelName(l slog.Level) string {
	switch {
	case l >= slog.LevelError:
		return "error"
	case l >= slog.LevelWarn:
		return "warn"
	case l >= slog.LevelInfo:
		return "info"
	}
	return "debug"
}

// timeOrNil returns nil for the zero time, else a pointer to t.
func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
