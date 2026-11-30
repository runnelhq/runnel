package workflow

import (
	"fmt"
	"slices"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/vars"
)

// resolveDurations resolves the durations with ${…} of a workflow (K2) by the rule of
// the number fields (R5b2): runnel validate checks a fixed value, the start of the run
// one with a variable, with the same message. w may be shared (cache of checked files)
// and stays unchanged: a workflow with such durations is copied. Without a scope
// (runnel validate) or without such durations, w is returned as it is.
func resolveDurations(w *model.Workflow, scope *vars.Scope) (*model.Workflow, model.Errors) {
	if scope == nil || !hasDeferred(w) {
		return w, nil
	}
	c := *w
	c.Actions = slices.Clone(w.Actions)
	var errs model.Errors
	resolve := func(path, label string, d *model.Duration) {
		if !d.Deferred() {
			return
		}
		s, err := scope.Expand(string(*d))
		if err == nil {
			_, err = model.Duration(s).Value()
		}
		if err != nil {
			errs = append(errs, w.ErrorAt(path, "%s: %v", label, err))
			return
		}
		*d = model.Duration(s)
	}
	resolve("$.settings.timeout", "settings.timeout", &c.Settings.Timeout)
	for i := range c.Actions {
		a := &c.Actions[i]
		path := fmt.Sprintf("$.actions[%d]", i)
		label := fmt.Sprintf("action %q", a.ID)
		resolve(path+".timeout", label+" timeout", &a.Timeout)
		resolve(path+".joinTimeout", label+" joinTimeout", &a.JoinTimeout)
		if a.Retry != nil && a.Retry.Backoff.Deferred() {
			retry := *a.Retry
			a.Retry = &retry
			resolve(path+".retry.backoff", label+" retry backoff", &retry.Backoff)
		}
	}
	return &c, errs
}

// hasDeferred reports whether a duration of the workflow holds ${…}.
func hasDeferred(w *model.Workflow) bool {
	if w.Settings.Timeout.Deferred() {
		return true
	}
	for i := range w.Actions {
		a := &w.Actions[i]
		if a.Timeout.Deferred() || a.JoinTimeout.Deferred() || (a.Retry != nil && a.Retry.Backoff.Deferred()) {
			return true
		}
	}
	return false
}
