package runs

import (
	"slices"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/history"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/transform"
)

// pipelineKinds maps the events of a pipeline to those of a workflow: transforms are
// reported as actions, so that clients handle both alike.
var pipelineKinds = map[pipeline.EventKind]workflow.EventKind{
	pipeline.RunStarted:        workflow.RunStarted,
	pipeline.RunFinished:       workflow.RunFinished,
	pipeline.TransformStarted:  workflow.ActionStarted,
	pipeline.TransformFinished: workflow.ActionFinished,
	pipeline.Log:               workflow.Log,
}

// recordPipeline applies an event of the pipeline engine to the run state and publishes it.
func (m *Manager) recordPipeline(id string, pe pipeline.Event) {
	we := workflow.Event{Kind: pipelineKinds[pe.Kind], Time: pe.Time, RunID: pe.RunID, ActionID: pe.TransformID,
		ActionType: pe.TransformType, Level: pe.Level, Message: pe.Message, Status: workflow.Status(pe.Status),
		Err: pe.Err, Duration: pe.Duration}
	var counts *pipeline.Counts
	if pe.Kind == pipeline.TransformFinished {
		c := pe.Counts
		counts = &c
	}
	m.apply(id, we, transformEnd{counts: counts, rows: pe.LinkRows, mapping: pe.Mapping})
}

// transformEnd is what a transform of a pipeline reports when it has finished: its counts,
// those of its outgoing links and the run of the pipeline of a mapping (S56c2).
type transformEnd struct {
	counts  *pipeline.Counts
	rows    map[int]int64
	mapping *transform.MappingRun
}

// prune drops the oldest finished runs beyond MaxRuns, and those of http triggers
// beyond MaxHTTPRuns. m.mu must be held.
func (m *Manager) prune() {
	for _, http := range []bool{false, true} {
		limit := MaxRuns
		if http {
			limit = MaxHTTPRuns
		}
		n := 0
		for _, id := range m.order {
			if isHTTP(m.runs[id]) == http {
				n++
			}
		}
		for i := 0; n > limit && i < len(m.order); {
			e := m.runs[m.order[i]]
			if isHTTP(e) != http || e.run.Status == StatusRunning {
				i++
				continue
			}
			m.remove(i)
			n--
		}
	}
}

func isHTTP(e *entry) bool { return strings.HasPrefix(e.run.Trigger, model.TriggerHTTP+":") }

// remove drops the run at position i of m.order. m.mu must be held.
func (m *Manager) remove(i int) {
	delete(m.runs, m.order[i])
	m.order = slices.Delete(m.order, i, i+1)
}

// Values of Spec.History (S38b2).
const (
	HistoryAll    = "all"
	HistoryErrors = "errors"
	HistoryNone   = "none"
)

// ended applies the history of a run that has ended and reports whether it is kept.
// m.mu must be held.
func (m *Manager) ended(e *entry) bool {
	close(e.done)
	d := time.Duration(e.run.DurationMs) * time.Millisecond
	if e.run.FinishedAt != nil {
		d = e.run.FinishedAt.Sub(e.run.StartedAt)
	}
	m.metrics.Add(e.run.Status, e.run.Trigger, d)
	if e.run.Trigger != "" {
		if m.byTrigger == nil {
			m.byTrigger = map[string]workflow.Status{}
		}
		m.byTrigger[e.run.Trigger] = e.run.Status
	}
	if e.run.Status == workflow.Failed {
		r := e.run
		r.Params, r.Outputs, r.LinkRows = nil, nil, nil
		m.lastFailed = &r
	}
	drop := e.history == HistoryNone || (e.history == HistoryErrors && e.run.Status == workflow.Succeeded)
	if m.recording(e) {
		m.rec.send(recOp{kind: recEnd, run: snapshot(e), hash: e.hash, nodes: copyActions(e), del: drop})
	}
	if !drop {
		return true
	}
	if i := slices.Index(m.order, e.run.ID); i >= 0 {
		m.remove(i)
	}
	return false
}

// record applies an event of the engine to the run state and publishes it.
func (m *Manager) record(id string, we workflow.Event) { m.apply(id, we, transformEnd{}) }

// apply applies an event to the run state and publishes it; f is what a finished
// transform of a pipeline reports.
func (m *Manager) apply(id string, we workflow.Event, f transformEnd) {
	counts, rows := f.counts, f.rows
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.runs[id]
	if e == nil { // pruned (cannot happen while running) or event before registration
		return
	}
	ev := Event{Kind: we.Kind, Time: we.Time, RunID: id, ActionID: we.ActionID, ActionType: we.ActionType,
		Message: we.Message, Status: we.Status, DurationMs: we.Duration.Milliseconds()}
	if we.Err != nil {
		ev.Error = we.Err.Error()
	}
	a := e.byID[we.ActionID]
	switch we.Kind {
	case workflow.RunStarted:
		e.run.StartedAt = we.Time
		ev.Message = e.run.Name
	case workflow.ActionStarted:
		if a != nil {
			t := we.Time
			a.Status, a.StartedAt, a.FinishedAt, a.DurationMs, a.Error = StatusRunning, &t, nil, 0, ""
			a.Runs++
		}
	case workflow.ActionWaiting:
		if a != nil {
			a.Status = workflow.Waiting
		}
	case workflow.ActionFinished, workflow.ActionSkipped:
		if a != nil {
			t := we.Time
			a.FinishedAt = &t
			a.Status, a.DurationMs, a.Error = we.Status, ev.DurationMs, ev.Error
			if we.Kind == workflow.ActionSkipped {
				a.Status = workflow.Skipped
				ev.Status = workflow.Skipped
			}
			a.Counts, a.Mapping = counts, f.mapping
			if m.recording(e) {
				m.rec.send(recOp{kind: recNode, run: Run{ID: id}, index: slices.Index(e.actions, a), node: *a})
			}
		}
		ev.Counts, ev.LinkRows, ev.Mapping = counts, rows, f.mapping
		for li, n := range rows {
			if li >= 0 && li < len(e.run.LinkRows) {
				e.run.LinkRows[li] = n
			}
		}
	case workflow.Log:
		ev.Level = levelName(we.Level)
		if len(e.log) >= MaxLogLines {
			e.log = e.log[1:]
			e.logTruncated = true
		}
		e.log = append(e.log, LogLine{Time: we.Time, Level: ev.Level, ActionID: we.ActionID, Message: we.Message})
		if m.recording(e) {
			e.logSeq++
			m.rec.send(recOp{kind: recLog, run: Run{ID: id},
				line: history.LogLine{Seq: e.logSeq, Time: we.Time, Level: ev.Level, ActionID: we.ActionID, Message: we.Message}})
		}
	case workflow.RunFinished:
		t := we.Time
		e.run.Status, e.run.FinishedAt, e.run.DurationMs, e.run.Error = we.Status, &t, ev.DurationMs, ev.Error
		e.run.Outputs, ev.Outputs = we.Outputs, we.Outputs
		ev.Message = e.run.Name
	}
	if e.history != HistoryNone {
		m.publish(ev)
	}
}

// publish stores an event and wakes all subscribers. m.mu must be held.
func (m *Manager) publish(ev Event) {
	m.seq++
	ev.Seq = m.seq
	if len(m.events) >= MaxEvents {
		m.events = m.events[1:]
	}
	m.events = append(m.events, ev)
	for k, w := range m.waiters {
		close(w)
		delete(m.waiters, k)
	}
}

// EventsSince returns the events after seq. If events after seq were already dropped,
// complete is false and the client should reload the state of the runs. The returned
// channel is closed when newer events arrive; a caller that stops waiting before that
// hands it to StopWaiting.
func (m *Manager) EventsSince(seq int64) (events []Event, complete bool, wake <-chan struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	complete = true
	if len(m.events) > 0 && seq < m.events[0].Seq-1 {
		complete = false
	}
	for _, ev := range m.events {
		if ev.Seq > seq {
			events = append(events, ev)
		}
	}
	w := make(chan struct{})
	m.waiters[w] = w
	return events, complete, w
}

// StopWaiting forgets a channel of EventsSince that the caller no longer waits on, e.g.
// when its client went away; otherwise it stays until the next event.
func (m *Manager) StopWaiting(wake <-chan struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.waiters, wake)
}

// Waiting returns the number of channels of EventsSince not yet closed or forgotten.
func (m *Manager) Waiting() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.waiters)
}

// LastSeq returns the sequence number of the latest event.
func (m *Manager) LastSeq() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.seq
}
