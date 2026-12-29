package prepare

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/model"
)

// Calls of other workflows (core.run-workflow, roadmap S11): the called workflow runs
// in the same project and environment, gets only the parameters given by the action
// (undeclared ones are an error) and returns its outputs. Its log goes to the log of
// the calling action, prefixed with "<workflow>/<action>: ".

// callChain describes the calls leading to a workflow, e.g. "a → b → a".
func callChain(chain []check.Caller, last string) string {
	names := make([]string, 0, len(chain)+1)
	for _, c := range chain {
		names = append(names, c.Name)
	}
	return strings.Join(append(names, last), " → ")
}

// workflows returns the runner for workflows called by the run of spec.
func (spec Spec) workflows(envName string) action.WorkflowRunner {
	chain := spec.callers()
	return func(ctx context.Context, call action.WorkflowCall) (map[string]any, error) {
		blocks, x, err := spec.resolve(model.KindWorkflow, call.Name)
		if err != nil {
			return nil, err
		}
		name, file := x.Name, filepath.FromSlash(blocks.File(x.Path))
		abs := check.Absolute(file)
		for _, c := range chain {
			if c.File == abs {
				return nil, fmt.Errorf("workflow %s calls itself (%s)", name, callChain(chain, name))
			}
		}
		data, err := readCalled(file, "workflow", name)
		if err != nil {
			return nil, err
		}
		child := Spec{
			Name: x.Path, Data: data, ProjectDir: spec.ProjectDir, Env: envName, Params: call.Params,
			Registry: spec.Registry, Transforms: spec.Transforms, Observer: forward(call.Log), File: file, chain: chain, strict: true,
			Request: spec.Request, Respond: spec.Respond, TriggerData: spec.TriggerData, Secrets: spec.Secrets, blocks: blocks, state: spec.state,
		}
		res, err := runCalled(ctx, child, name)
		return res.Outputs, err
	}
}

// callers is the chain of calls for the workflows and pipelines the run of spec calls:
// those that called it, then itself.
func (spec Spec) callers() []check.Caller {
	return append(slices.Clone(spec.chain), check.Caller{File: check.Absolute(spec.file()), Name: model.NameOf(spec.file())})
}

// runCalled prepares and runs a called workflow name; the error says why it could not
// start or failed. What it sets of the state counts for the caller if it succeeds.
func runCalled(ctx context.Context, child Spec, name string) (workflow.Result, error) {
	child.state = child.state.Call()
	p, err := Prepare(child)
	if err != nil {
		if diags, ok := errors.AsType[model.Errors](err); ok {
			return workflow.Result{}, fmt.Errorf("workflow %s cannot be started: %s", name, onlyErrors(diags))
		}
		return workflow.Result{}, fmt.Errorf("workflow %s cannot be started: %w", name, err)
	}
	res := p.Runner.Run(ctx)
	switch res.Status {
	case workflow.Succeeded:
		child.state.Done()
		return res, nil
	case workflow.Cancelled:
		if err := ctx.Err(); err != nil {
			return res, err
		}
	}
	return res, fmt.Errorf("workflow %s failed: %w", name, res.Err)
}

// resolve finds the workflow or pipeline a call names among the building blocks of the
// run (ADR 0032); they are looked up now if Prepare did not.
func (spec Spec) resolve(kind, name string) (*model.Blocks, model.Block, error) {
	blocks := spec.blocks
	if blocks == nil {
		var err error
		if blocks, err = check.ScanBlocks(spec.ProjectDir, spec.file()); err != nil {
			return nil, model.Block{}, fmt.Errorf("cannot look up %s %q: %w", model.KindWord(kind), name, err)
		}
		if blocks == nil {
			return nil, model.Block{}, fmt.Errorf("cannot look up %s %q: no project and no file", model.KindWord(kind), name)
		}
	}
	x, err := blocks.Resolve(kind, name)
	return blocks, x, err
}

// readCalled reads the file of a called workflow or pipeline (what) name.
func readCalled(file, what, name string) ([]byte, error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("unknown %s %q (its file was removed)", what, name)
	} else if err != nil {
		return nil, fmt.Errorf("cannot read %s %s: %w", what, name, err)
	}
	return data, nil
}

func onlyErrors(diags model.Errors) string {
	var msgs []string
	for _, d := range diags {
		if d.Severity != model.SeverityWarning {
			msgs = append(msgs, d.Error())
		}
	}
	return strings.Join(msgs, "; ")
}

// forward writes the events of a called workflow to the log of the calling action,
// with the words of the log of a run (Describe).
func forward(log func(slog.Level, string)) func(workflow.Event) {
	if log == nil {
		return nil
	}
	name := ""
	return func(e workflow.Event) {
		kind := stepLine
		switch e.Kind {
		case workflow.RunStarted:
			name, kind = e.Message, startLine
		case workflow.RunFinished:
			kind = endLine
		case workflow.Log:
			kind = logLine
		}
		if l, ok := Describe(name, "", e); ok {
			nested(log, name, l, kind)
		}
	}
}

// lineKind tells nested what a line of a called run is about.
type lineKind int

const (
	stepLine  lineKind = iota // an action or transform started, waits, ended …
	logLine                   // a message logged by the run
	startLine                 // the run started
	endLine                   // the run ended
)

// nested writes a line of a called run to the log of the calling action. The calling
// action reports a failure itself, so problems of the called run are warnings and the
// end of the run is only told on success; the messages it logs keep their levels; all
// else is a detail (debug). Lines of steps are prefixed with "name/step: ".
func nested(log func(slog.Level, string), name string, l Line, kind lineKind) {
	level := l.Level
	switch {
	case kind == logLine:
	case kind == endLine && level > slog.LevelInfo:
		return
	case kind == endLine:
	case level >= slog.LevelWarn:
		level = slog.LevelWarn
	default:
		level = slog.LevelDebug
	}
	switch {
	case kind == startLine || kind == endLine:
		log(level, l.Msg)
	case l.Step == "":
		log(level, name+": "+l.Msg)
	default:
		log(level, name+"/"+l.Step+": "+l.Msg)
	}
}
