package triggers

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/model"
)

// MaxChain is the most runs in a chain of after triggers (ADR 0035), the first run
// included: the run that would be the eleventh is not started. It catches cycles the
// check of the trigger files does not see, e.g. files changed while runs are running.
const MaxChain = 10

// Ended is a run of the server that has ended, or the start of a trigger's target that
// failed (status failed, no ID), for the after triggers that wait for it (ADR 0035).
type Ended struct {
	// ID is the id of the run; empty when it did not start.
	ID string
	// Path is the file of the workflow or pipeline, relative to the project with "/".
	Path string
	// Kind is workflow or pipeline, Name the name of the workflow or pipeline; they
	// describe the run in the chain.
	Kind, Name string
	// Status is succeeded, failed or cancelled.
	Status string
	// Chain names the runs of the chain before this one (StartRequest.Chain).
	Chain []string
	// Data is trigger.run for the runs the after triggers start (StartRequest.Trigger).
	Data map[string]any
}

// link describes the run in a chain, e.g. "workflow import".
func (r Ended) link() string {
	if r.Name == "" {
		return r.Kind + " " + r.Path
	}
	return r.Kind + " " + r.Name
}

// RunEnded starts the targets of the after triggers that wait for the ended run r, each
// according to its overlap. A run that would be the eleventh of a chain is not started
// (MaxChain); the server log names the chain. RunEnded does nothing while the triggers
// are off.
func (s *Scheduler) RunEnded(r Ended) {
	if s.opts.Off {
		return
	}
	s.mu.Lock()
	var due []*entry
	for _, e := range s.entries {
		if e.t.Type == model.TriggerAfter && e.runs() && e.t.WaitsFor(r.Path, r.Status) {
			due = append(due, e)
		}
	}
	s.mu.Unlock()
	if len(due) == 0 {
		return
	}
	chain := append(slices.Clone(r.Chain), r.link())
	now := s.opts.Now()
	for _, e := range due {
		if len(chain) >= MaxChain {
			s.tooLong(e, now, chain)
			continue
		}
		// Counting the running runs and starting one is atomic (overlap: skip), as runs
		// of the same workflow can end at the same time.
		e.startMu.Lock()
		s.start(e, now, StartRequest{History: e.t.HistoryMode(), Parent: r.ID, Chain: chain, Trigger: map[string]any{"run": r.Data}}, nil)
		e.startMu.Unlock()
	}
}

// tooLong records and logs that the target of e is not started: it would be a run after
// a chain of MaxChain runs.
func (s *Scheduler) tooLong(e *entry, now time.Time, chain []string) {
	t := e.t
	path := strings.Join(append(slices.Clone(chain), t.TargetText()), " → ")
	msg := fmt.Sprintf("a chain of after triggers has at most %d runs: %s", MaxChain, path)
	s.mu.Lock()
	e.last = &Fired{Time: now, Error: msg}
	s.mu.Unlock()
	s.opts.Warn(fmt.Sprintf("trigger %q: %s was not started: %s", t.Name, t.TargetText(), msg))
}
