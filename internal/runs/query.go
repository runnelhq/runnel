package runs

import (
	"context"
	"slices"

	"github.com/runnelhq/runnel/internal/history"
)

// Runs returns the runs in memory and, with a history, the newest ones from it; newest
// first, at most MaxRuns+MaxHTTPRuns. A history that cannot be read is reported as error
// together with the runs in memory.
func (m *Manager) Runs(ctx context.Context) ([]Run, error) {
	return m.Find(ctx, history.Filter{})
}

// MaxList is the most runs Find returns; DefaultList those without a limit.
const (
	MaxList     = 1000
	DefaultList = MaxRuns + MaxHTTPRuns
)

// Find returns the runs that match f (S26b), from memory and the history, newest first,
// at most f.Limit (DefaultList if 0, at most MaxList).
func (m *Manager) Find(ctx context.Context, f history.Filter) ([]Run, error) {
	if f.Limit <= 0 {
		f.Limit = DefaultList
	}
	f.Limit = min(f.Limit, MaxList)
	m.mu.Lock()
	out := make([]Run, 0, len(m.order))
	// The state in memory is the current one; the history may lag behind (it is written
	// in the background), e.g. still "running" for a run that has just ended. So a run in
	// memory is never taken from the history, whether or not it matches f.
	inMemory := make(map[string]bool, len(m.order))
	for _, id := range slices.Backward(m.order) {
		r := m.runs[id].run
		inMemory[id] = true
		if matches(r, f) {
			r.LinkRows = slices.Clone(r.LinkRows)
			out = append(out, r)
		}
	}
	store := m.store
	m.mu.Unlock()
	if store == nil {
		if len(out) > f.Limit {
			out = out[:f.Limit]
		}
		return out, nil
	}
	stored, err := store.Find(ctx, f)
	if err != nil {
		return out, err
	}
	runs := make([]Run, 0, len(stored))
	for _, h := range stored {
		if inMemory[h.ID] {
			continue
		}
		r, err := fromHistory(h)
		if err != nil {
			return out, err
		}
		runs = append(runs, r)
	}
	return mergeRuns(out, runs, f.Limit), nil
}

// matches reports whether a run in memory matches a filter.
func matches(r Run, f history.Filter) bool {
	return (f.Status == "" || string(r.Status) == f.Status) && (f.Path == "" || r.Path == f.Path) &&
		(f.Trigger == "" || r.Trigger == f.Trigger || f.Trigger == history.TriggerEditor && r.Trigger == "") &&
		(f.Parent == "" || r.Parent == f.Parent) && (f.Before == "" || r.ID < f.Before)
}

// Get returns a run with its actions and log, from memory or else from the history.
func (m *Manager) Get(ctx context.Context, id string) (Detail, bool, error) {
	m.mu.Lock()
	if e := m.runs[id]; e != nil {
		defer m.mu.Unlock()
		return detailOf(e), true, nil
	}
	store := m.store
	m.mu.Unlock()
	if store == nil {
		return Detail{}, false, nil
	}
	h, ok, err := store.Get(ctx, id)
	if !ok || err != nil {
		return Detail{}, false, err
	}
	d, err := detailFromHistory(h)
	return d, err == nil, err
}

// detailOf returns the state of a run. m.mu must be held.
func detailOf(e *entry) Detail {
	d := Detail{Run: e.run, Log: slices.Clone(e.log), LogTruncated: e.logTruncated}
	d.LinkRows = slices.Clone(e.run.LinkRows)
	for _, a := range e.actions {
		c := *a
		d.Actions = append(d.Actions, &c)
	}
	if d.Log == nil {
		d.Log = []LogLine{}
	}
	return d
}

// Wait waits until a run has ended or ctx is done and returns its state; false if
// there is no such run. It also returns the state of a run that history drops when it
// ends, if it was running when Wait was called; a caller that started the run uses
// WaitLaunched, which cannot miss it.
func (m *Manager) Wait(ctx context.Context, id string) (Detail, bool) {
	m.mu.Lock()
	e := m.runs[id]
	m.mu.Unlock()
	if e == nil {
		return Detail{}, false
	}
	return m.waitEntry(ctx, e), true
}

// WaitLaunched waits like Wait for the run that Launch started from p, and returns its
// state even if the run has already ended and its history (errors, none) dropped it from
// memory: unlike Wait by id, it cannot miss a run that ends before it is called. False
// if p was not launched.
func (m *Manager) WaitLaunched(ctx context.Context, p *Pending) (Detail, bool) {
	m.mu.Lock()
	e := p.e
	m.mu.Unlock()
	if e == nil {
		return Detail{}, false
	}
	return m.waitEntry(ctx, e), true
}

// waitEntry waits until the run of e has ended or ctx is done and returns its state.
func (m *Manager) waitEntry(ctx context.Context, e *entry) Detail {
	select {
	case <-e.done:
	case <-ctx.Done():
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return detailOf(e)
}

// IsRunning reports whether a run is running, without copying its state like Get.
func (m *Manager) IsRunning(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.runs[id]
	return e != nil && e.run.Status == StatusRunning
}

// Cancel stops a running run. It reports whether the run exists and whether it was
// still running.
func (m *Manager) Cancel(id string) (found, running bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.runs[id]
	if e == nil {
		return false, false
	}
	if e.run.Status != StatusRunning {
		return true, false
	}
	e.cancel()
	return true, true
}
