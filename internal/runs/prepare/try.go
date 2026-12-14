package prepare

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/composite"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/model"
)

// Try is a run of a composite action on its own (Try in the editor, E44b3a): it is
// called like a step of a workflow with the values With, checked the same way (required
// fields, types, connections, secrets only in the fields for secrets; an internal one
// cannot be called from a workflow). The run reports the events of the inner actions
// with their ids, and the outputs of the composite action as those of the run.
type Try struct {
	// With holds the values of the fields, as under with: of a step that uses it.
	With map[string]any
}

// TryStep is the id of the step that calls the composite action in the run of a Try.
const TryStep = "try"

// prepareTry prepares the run of a Try: a workflow in memory with a step of the type
// of the composite action, whose events are left out in favour of those of the inner
// actions.
func prepareTry(spec Spec) (*Prepared, error) {
	p := &Prepared{}
	if spec.ProjectDir == "" {
		return p, errors.New("a composite action can only be tried in a project")
	}
	c, err := model.ParseCompositeAction(spec.Name, spec.Data)
	if err != nil {
		return p, err
	}
	spec.blocks = check.Blocks(spec.ProjectDir, spec.file())
	problems, err := check.CompositeActions(spec.Registry, spec.ProjectDir, spec.blocks)
	if err != nil {
		return p, err
	}
	if own := ofFile(problems, spec.file(), spec.Name); own.HasErrors() {
		own.Sort()
		return p, own
	}
	if err := composite.CheckValues(c, spec.Try.With); err != nil {
		return p, err
	}
	w, diags, err := tryWorkflow(composite.Type(model.ProjectNamespace, c), spec.Try.With)
	if err != nil {
		return p, err
	}
	w.Name = c.Name
	t := &tryEvents{observer: spec.Observer}
	spec.Observer, spec.inner = t.outer, t.inner
	if err := prepareWorkflow(spec, p, w, diags); err != nil {
		return p, plain(err)
	}
	content := *c.Content // the steps of the run are those inside
	content.Name = c.Name
	p.Workflow = &content
	return p, nil
}

// tryWorkflow returns the workflow that calls the composite action of type typ with the
// values with, read like a file, so that it is checked like one; the values are given as
// JSON, which is YAML.
func tryWorkflow(typ string, with map[string]any) (*model.Workflow, model.Errors, error) {
	values, err := json.Marshal(with)
	if err != nil {
		return nil, nil, fmt.Errorf("with: %w", err)
	}
	text := fmt.Sprintf("kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: %s }\n  - id: %s\n    type: %s\n    with: %s\nlinks:\n  - { from: start, to: %s }\n",
		model.ActionTypeStart, TryStep, typ, values, TryStep)
	w, err := model.ParseWorkflow(TryStep+".workflow.yaml", []byte(text))
	if err != nil {
		return nil, nil, plain(err)
	}
	diags := w.Validate()
	if diags.HasErrors() {
		return nil, nil, plain(diags)
	}
	return w, diags, nil
}

// ofFile returns the problems of the file at path file, named name in messages.
func ofFile(problems model.Errors, file, name string) model.Errors {
	var own model.Errors
	for _, e := range problems {
		if filepath.Clean(e.File) == filepath.Clean(file) {
			named := *e
			named.File = name
			own = append(own, &named)
		}
	}
	return own
}

// plain returns problems of the workflow in memory as one error: they concern the values
// of the Try, not a place in a file.
func plain(err error) error {
	var diags model.Errors
	if !errors.As(err, &diags) {
		return err
	}
	msgs := make([]string, 0, len(diags))
	for _, d := range diags {
		if d.Severity == model.SeverityError {
			msgs = append(msgs, tryPrefix.ReplaceAllString(d.Msg, ""))
		}
	}
	return errors.New(strings.Join(msgs, "; "))
}

// tryPrefix is the start of the messages about the step that calls the composite
// action, e.g. `action "try" (project.greet): `; the step is not in a file.
var tryPrefix = regexp.MustCompile(`^action "` + TryStep + `"( \([^)]*\))?: `)

// tryEvents passes on the events of a Try: of the run, of the inner actions, and the
// outputs of the composite action as those of the run.
type tryEvents struct {
	observer func(workflow.Event)
	mu       sync.Mutex
	outputs  map[string]any
}

// outer receives the events of the workflow in memory: its own steps are left out.
func (t *tryEvents) outer(e workflow.Event) {
	switch e.Kind {
	case workflow.RunStarted:
	case workflow.RunFinished:
		t.mu.Lock()
		if e.Status == workflow.Succeeded {
			e.Outputs = t.outputs
		}
		t.mu.Unlock()
	default:
		if e.ActionID != "" {
			return
		}
	}
	if t.observer != nil {
		t.observer(e)
	}
}

// inner receives the events of the inner actions, and at the end the outputs.
func (t *tryEvents) inner(e workflow.Event) {
	if e.Kind == workflow.RunFinished {
		t.mu.Lock()
		t.outputs = e.Outputs
		t.mu.Unlock()
		return
	}
	if t.observer != nil {
		t.observer(e)
	}
}
