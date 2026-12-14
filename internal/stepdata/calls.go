package stepdata

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/model"
)

// Call returns the recorder for the steps inside a composite action in entry (from 1; 0
// without forEach) of this execution (workflow.CallTrace, E44b4a): w is its content and
// reg the action types of the run. A later attempt replaces the data of the earlier one;
// the bytes it kept still count for MaxRunBytes.
func (e *stepExec) Call(entry int, w *model.Workflow, reg *action.Registry) workflow.StepRecorder {
	r := e.r
	c := newRecorder(r.shared, w, reg, r.mask, r.resolve, r.project, r.typesOf)
	r.mu.Lock()
	defer r.mu.Unlock()
	if entry > 0 && entry <= len(e.entries) {
		e.entries[entry-1].call = c
	} else {
		e.call = c
	}
	return c
}

// hasCalls reports whether an execution or entry of execs has data of a call. r.mu must
// be held.
func hasCalls(execs []*stepExec) bool {
	for _, e := range execs {
		if e.call != nil {
			return true
		}
		for _, en := range e.entries {
			if en.call != nil {
				return true
			}
		}
	}
	return false
}

// CallRef names a call of a composite action in a run: the action, its execution (from
// 1; 0: the last) and the entry of forEach (from 1; 0: none).
type CallRef struct {
	Action     string
	Run, Entry int
}

// ParseCall reads the path of a call, e.g. "orders", "orders:2", "orders:1:3" or, for a
// composite action inside another one, "orders/folder" (GET /runs/{id}/steps?call=).
func ParseCall(s string) ([]CallRef, error) {
	if s == "" {
		return nil, nil
	}
	parts := strings.Split(s, "/")
	if len(parts) > maxCallDepth {
		return nil, fmt.Errorf("invalid call %q: more than %d levels", s, maxCallDepth)
	}
	refs := make([]CallRef, len(parts))
	for i, p := range parts {
		f := strings.Split(p, ":")
		if f[0] == "" || len(f) > 3 {
			return nil, fmt.Errorf("invalid call %q (expected <action>[:<run>[:<entry>]], levels separated by /)", s)
		}
		refs[i].Action = f[0]
		for j, n := range []*int{&refs[i].Run, &refs[i].Entry} {
			if len(f) <= j+1 {
				break
			}
			x, err := strconv.Atoi(f[j+1])
			if err != nil || x < 1 {
				return nil, fmt.Errorf("invalid call %q: %q is not a number from 1", s, f[j+1])
			}
			*n = x
		}
	}
	return refs, nil
}

// maxCallDepth is the deepest call a path may name (composite.MaxDepth).
const maxCallDepth = 10

// In returns the recorder of the steps inside the call named by path; r itself for an
// empty path. ErrNoStep: no such action, execution, entry or call.
func (r *Recorder) In(path []CallRef) (*Recorder, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ref := range path {
		execs := r.execs[ref.Action]
		run := ref.Run
		if run == 0 {
			run = len(execs)
		}
		if run < 1 || run > len(execs) {
			return nil, ErrNoStep
		}
		e := execs[run-1]
		next := e.call
		if ref.Entry != 0 {
			if ref.Entry > len(e.entries) {
				return nil, ErrNoStep
			}
			next = e.entries[ref.Entry-1].call
		}
		if next == nil {
			return nil, ErrNoStep
		}
		r = next // the same lock
	}
	return r, nil
}
