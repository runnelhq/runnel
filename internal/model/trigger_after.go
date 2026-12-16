package model

import (
	"fmt"
	"slices"
	"strings"
)

// Triggers of type after (S74, ADR 0035): they start their target when a run of another
// workflow or pipeline of the project has ended with one of the states in with.status.

// checkAfter checks the fields of an after trigger: exactly one workflow or pipeline by
// name under with:, and the states.
func (t *Trigger) checkAfter() Errors {
	s, w := t.src, t.With
	var errs Errors
	switch {
	case w.Workflow == "" && w.Pipeline == "":
		errs = append(errs, s.errorf("$.with", "missing the run to wait for: give workflow: <name> or pipeline: <name> under with"))
	case w.Workflow != "" && w.Pipeline != "":
		errs = append(errs, s.errorf("$.with.pipeline", "an after trigger waits for either a workflow or a pipeline, not both; remove workflow or pipeline"))
	default:
		kind, name := t.Source()
		if msg := CheckRefName(kind, name); msg != "" {
			errs = append(errs, s.errorf(t.SourceField(), "%s", msg))
		}
	}
	if w.Status != nil && len(w.Status) == 0 {
		errs = append(errs, s.errorf("$.with.status", "status is empty; name the states that start the trigger (%s) or leave status out for succeeded", strings.Join(afterStatuses, ", ")))
	}
	seen := map[string]bool{}
	for i, st := range w.Status {
		at := fmt.Sprintf("$.with.status[%d]", i)
		switch {
		case !slices.Contains(afterStatuses, st):
			errs = append(errs, s.errorf(at, "unknown status %q (expected %s)", st, strings.Join(afterStatuses, ", ")))
		case seen[st]:
			errs = append(errs, s.errorf(at, "status %s is given twice", st))
		}
		seen[st] = true
	}
	return errs
}

// Source returns the kind (Workflow or Pipeline) and the name of the run an after
// trigger waits for; Workflow if it names none.
func (t *Trigger) Source() (kind, name string) {
	if t.With.Pipeline != "" && t.With.Workflow == "" {
		return KindPipeline, t.With.Pipeline
	}
	return KindWorkflow, t.With.Workflow
}

// SourceField returns the YAML path of the field that names the run an after trigger
// waits for: $.with.workflow or $.with.pipeline.
func (t *Trigger) SourceField() string {
	kind, _ := t.Source()
	return "$.with." + KindWord(kind)
}

// SourceText describes the run an after trigger waits for, e.g. "after workflow import".
func (t *Trigger) SourceText() string {
	kind, name := t.Source()
	return "after " + KindWord(kind) + " " + name
}

// AfterStatuses returns the states that start an after trigger: with.status, succeeded
// if it is not given.
func (t *Trigger) AfterStatuses() []string {
	if len(t.With.Status) == 0 {
		return []string{StatusSucceeded}
	}
	return slices.Clone(t.With.Status)
}

// ResolveSource finds the file of the run an after trigger waits for among the building
// blocks of the project. The error is located at the field that names it.
func (t *Trigger) ResolveSource(b *Blocks) (Block, error) {
	kind, name := t.Source()
	x, err := b.Resolve(kind, name)
	if err != nil {
		t.sourceFile = ""
		return Block{}, t.ErrorAt(t.SourceField(), "%v", err)
	}
	t.sourceFile = x.Path
	return x, nil
}

// SourceFile returns the file of the run an after trigger waits for, found by
// ResolveSource, relative to the project with "/"; "" if it was not found (yet).
func (t *Trigger) SourceFile() string { return t.sourceFile }

// WaitsFor reports whether an ended run of the file path (relative to the project with
// "/") with the state status starts the after trigger t.
func (t *Trigger) WaitsFor(path, status string) bool {
	if t.Type != TriggerAfter || t.sourceFile == "" || t.sourceFile != path {
		return false
	}
	if len(t.With.Status) == 0 {
		return status == StatusSucceeded
	}
	return slices.Contains(t.With.Status, status)
}

// AfterCycle returns the workflows and pipelines through which runs started by after
// triggers would start each other without end, beginning and ending with the run t
// waits for, e.g. ["workflow a", "workflow b", "workflow a"]; nil if t is in no cycle.
// triggers are the triggers of the project that start runs; t replaces the one with
// its name, so that a file being edited counts with its new content. via names the
// after trigger of each step, t first: via[i] starts path[i+1] after path[i]; of
// several, the first by name.
func AfterCycle(t *Trigger, triggers []*Trigger) (path, via []string) {
	if t.Type != TriggerAfter || !t.IsEnabled() {
		return nil, nil
	}
	node := func(kind, name string) string { return KindWord(kind) + " " + name }
	next := map[string][]string{}
	by := map[[2]string]string{}
	for _, u := range triggers {
		if u.Name == t.Name {
			continue
		}
		if u.Type == TriggerAfter && u.IsEnabled() {
			from, to := node(u.Source()), node(u.Target())
			next[from] = append(next[from], to)
			if name, ok := by[[2]string{from, to}]; !ok || u.Name < name {
				by[[2]string{from, to}] = u.Name
			}
		}
	}
	start, first := node(t.Source()), node(t.Target())
	by[[2]string{start, first}] = t.Name
	// Breadth first from the target of t back to its source: the shortest cycle.
	prev := map[string]string{first: start}
	queue := []string{first}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		if n == start {
			path = cyclePath(prev, start)
			via = make([]string, len(path)-1)
			for i := range via {
				via[i] = by[[2]string{path[i], path[i+1]}]
			}
			return path, via
		}
		targets := slices.Clone(next[n])
		slices.Sort(targets)
		for _, m := range targets {
			if _, ok := prev[m]; !ok {
				prev[m] = n
				queue = append(queue, m)
			}
		}
	}
	return nil, nil
}

// cyclePath follows prev back from start to start: start → … → start.
func cyclePath(prev map[string]string, start string) []string {
	path := []string{start}
	for n := prev[start]; n != start; n = prev[n] {
		path = append(path, n)
	}
	path = append(path, start)
	slices.Reverse(path)
	return path
}
