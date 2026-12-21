package core

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
	"github.com/runnelhq/runnel/internal/transforms/transformtest"
)

func TestWorkflowExecutorConfig(t *testing.T) {
	for _, tt := range []struct {
		with map[string]any
		want string
	}{
		{map[string]any{}, `missing required field "workflow"`},
		{map[string]any{"workflow": "${NAME}"}, "give the name of the workflow itself, not ${…} or {{ … }}"},
		{map[string]any{"workflow": "a", "params": map[string]any{"X": "{{ record. }}"}}, "unexpected end of expression"},
		{map[string]any{"workflow": "a", "groupBy": "size", "groupSize": "0"}, "groupSize: \"0\" is not a whole number from 1 to 100000"},
		{map[string]any{"workflow": "a", "groupBy": "field"}, "groupField: groupBy: field needs the field"},
	} {
		if _, err := workflowExecutorDefinition.New(tt.with); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%v: %v, want %q", tt.with, err, tt.want)
		}
	}
}

// fakeWorkflow stands in for a workflow with the outputs GREETING and COUNT; it fails
// for NAME "x" and notes the parameters of its runs.
type fakeWorkflow struct{ runs *[]map[string]string }

func (fakeWorkflow) Outputs() record.Schema {
	return record.Schema{}.With("GREETING", record.String).With("COUNT", record.Int)
}

func (w fakeWorkflow) run(params map[string]string) func(context.Context, func(slog.Level, string)) (transform.WorkflowRun, error) {
	return func(_ context.Context, log func(slog.Level, string)) (transform.WorkflowRun, error) {
		*w.runs = append(*w.runs, params)
		log(slog.LevelInfo, "greet/log: hello "+params["NAME"])
		if params["NAME"] == "x" {
			return transform.WorkflowRun{RunID: "W2"}, errors.New("workflow greet failed: no x")
		}
		return transform.WorkflowRun{RunID: "W1", Outputs: map[string]any{"GREETING": "hello " + params["NAME"], "COUNT": 2}}, nil
	}
}

func (fakeWorkflow) Run(context.Context, func(slog.Level, string)) (transform.WorkflowRun, error) {
	panic("prepared per run")
}

// runWorkflow is fakeWorkflow prepared for the parameters of one run.
type runWorkflow struct {
	fakeWorkflow
	params map[string]string
}

func (w runWorkflow) Run(ctx context.Context, log func(slog.Level, string)) (transform.WorkflowRun, error) {
	return w.run(w.params)(ctx, log)
}

// initWorkflowExecutor runs Init with the targets sent, ok and audit; calls are what
// the workflow was asked for.
func initWorkflowExecutor(t *testing.T, with map[string]any, w fakeWorkflow, werr error, calls *[]transform.WorkflowCall) (transform.Transform, *transform.InitContext) {
	t.Helper()
	tr := transformtest.New(t, workflowExecutorDefinition, with)
	ic := transform.NewInitContext(schemaOf(false, "kdnr", "name"))
	ic.Targets = []string{"sent", "ok", "audit"}
	ic.Workflows = func(c transform.WorkflowCall) (transform.CalledWorkflow, error) {
		*calls = append(*calls, c)
		if werr != nil {
			return nil, werr
		}
		return runWorkflow{w, c.Params}, nil
	}
	out, err := tr.(transform.Initializer).Init(ic)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(out.Names(), ",") != "kdnr,name" {
		t.Errorf("schema of main %+v", out)
	}
	return tr, ic
}

func TestWorkflowExecutorSchema(t *testing.T) {
	var runs []map[string]string
	var calls []transform.WorkflowCall
	with := map[string]any{"workflow": "greet", "outputs": "sent", "results": "audit",
		"params": map[string]any{"NAME": "{{ record.name }}", "MODE": "test", "status": "x"}}
	tr, ic := initWorkflowExecutor(t, with, fakeWorkflow{&runs}, nil, &calls)
	if p := problems(ic); p != "" {
		t.Errorf("problems %s", p)
	}
	// Init checks the workflow with the fixed parameters; NAME comes per run.
	if len(calls) != 1 || !calls[0].Check || calls[0].Name != "greet" || calls[0].Params["MODE"] != "test" || strings.Join(calls[0].Later, ",") != "NAME" {
		t.Errorf("calls %+v", calls)
	}
	targets := ic.TargetSchemas()
	if s := targets["sent"]; strings.Join(s.Names(), ",") != "GREETING,COUNT" || s.Open {
		t.Errorf("outputs %+v", s)
	}
	if s := targets["audit"]; strings.Join(s.Names(), ",") != "runId,status,durationMs,error,MODE,NAME" {
		t.Errorf("results %+v", s)
	}
	if main := tr.(*workflowExecutor).ex.main; strings.Join(main, ",") != "ok" {
		t.Errorf("main %v", main)
	}

	for _, tt := range []struct {
		with map[string]any
		err  error
		want string
	}{
		{map[string]any{"workflow": "greet", "outputs": "sent", "results": "sent"}, nil, `results: outputs and results both name "sent"`},
		{map[string]any{"workflow": "greet", "outputs": "snet"}, nil, `outputs: no data link leads to "snet" (did you mean "sent"?)`},
		{map[string]any{"workflow": "greet", "params": map[string]any{"N": "{{ record.nmea }}"}}, nil, `params.N: field "nmea" does not exist`},
		{map[string]any{"workflow": "greet"}, errors.New("unknown workflow \"greet\""), `workflow: unknown workflow "greet"`},
	} {
		_, ic := initWorkflowExecutor(t, tt.with, fakeWorkflow{&runs}, tt.err, &calls)
		if !strings.Contains(problems(ic), tt.want) {
			t.Errorf("%v: %q, want %q", tt.with, problems(ic), tt.want)
		}
	}
}

func TestWorkflowExecutorRun(t *testing.T) {
	var runs []map[string]string
	var calls []transform.WorkflowCall
	with := map[string]any{"workflow": "greet", "outputs": "sent", "results": "audit", "groupBy": "field", "groupField": "kdnr",
		"params": map[string]any{"NAME": "{{ record.name }}"}}
	tr, _ := initWorkflowExecutor(t, with, fakeWorkflow{&runs}, nil, &calls)
	rec := func(kdnr int64, name string) record.Record {
		return record.New(record.Field{Name: "kdnr", Value: kdnr}, record.Field{Name: "name", Value: name})
	}
	out, logged, err := runExecutor(t, tr, rec(1, "a"), rec(1, "b"), rec(2, "x"), rec(3, "c"))
	if err != nil {
		t.Fatal(err)
	}
	// A run per group with the parameters of its first record.
	if len(runs) != 3 || runs[0]["NAME"] != "a" || runs[1]["NAME"] != "x" {
		t.Errorf("runs %v", runs)
	}
	// The outputs of the runs that succeeded; the records of those to main, of the
	// failed one to the error link; a record per run.
	if len(out["sent"]) != 2 || Format(out["sent"][0]) != `{GREETING: "hello a", COUNT: 2}` {
		t.Errorf("outputs %v", out["sent"])
	}
	if len(out["ok"]) != 3 || len(out["error"]) != 1 || len(out["audit"]) != 3 {
		t.Fatalf("out %v", out)
	}
	if msg, _ := out["error"][0].Get("_error"); msg != "run 2: workflow greet failed: no x" {
		t.Errorf("error %v", msg)
	}
	if got := Format(out["audit"][1]); !strings.HasPrefix(got, `{runId: "W2", status: "failed", durationMs: `) || !strings.HasSuffix(got, `error: "workflow greet failed: no x", NAME: "x"}`) {
		t.Errorf("failed result %s", got)
	}
	var lines []string
	for _, l := range logged {
		lines = append(lines, l.Msg)
	}
	log := strings.Join(lines, "\n")
	if !strings.Contains(log, "greet/log: hello a") || !strings.Contains(log, "3 runs of workflow greet: 2 succeeded, 1 failed") {
		t.Errorf("log %s", log)
	}
}

func TestWorkflowExecutorNotAvailable(t *testing.T) {
	tr := transformtest.New(t, workflowExecutorDefinition, map[string]any{"workflow": "greet"})
	if _, _, err := runExecutor(t, tr, record.New()); err == nil || err.Error() != "running workflows is not available here" {
		t.Errorf("err %v", err)
	}
}
