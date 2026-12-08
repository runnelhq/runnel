package core

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/actions/actiontest"
)

func TestRunWorkflowConfig(t *testing.T) {
	actiontest.ConfigError(t, runWorkflowDefinition, nil, `missing required field "workflow"`)
	actiontest.ConfigError(t, runWorkflowDefinition, map[string]any{"workflow": "a.workflow.yaml", "parameters": map[string]any{}}, `unknown field "parameters"`)
	actiontest.ConfigError(t, runWorkflowDefinition, map[string]any{"workflow": "a.workflow.yaml", "params": "X=1"}, `field "params"`)
}

func TestRunWorkflowPassesParamsAndReturnsOutputs(t *testing.T) {
	a := actiontest.New(t, runWorkflowDefinition, map[string]any{
		"workflow": "child",
		"params": map[string]any{
			"NAME": "Ada", "COUNT": 3, "RATE": 1.5, "ON": true,
			"DAY": time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC), "LIST": []any{"a", "b"},
		},
	})
	var gotPath string
	var gotParams map[string]string
	ec := &action.ExecContext{RunWorkflow: func(_ context.Context, path string, params map[string]string) (map[string]any, error) {
		gotPath, gotParams = path, params
		return map[string]any{"ROWS": 42}, nil
	}}
	res, err := a.Execute(context.Background(), ec)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "child" {
		t.Errorf("name %q", gotPath)
	}
	want := map[string]string{"NAME": "Ada", "COUNT": "3", "RATE": "1.5", "ON": "true", "DAY": "2026-11-20T00:00:00Z", "LIST": `["a","b"]`}
	for k, v := range want {
		if gotParams[k] != v {
			t.Errorf("param %s = %q, want %q", k, gotParams[k], v)
		}
	}
	if out, ok := res.Output.(map[string]any); !ok || out["ROWS"] != 42 {
		t.Errorf("output %#v", res.Output)
	}

	// Without outputs, the output is an empty map (so that expressions can test it).
	ec.RunWorkflow = func(context.Context, string, map[string]string) (map[string]any, error) { return nil, nil }
	if res, _ := a.Execute(context.Background(), ec); res.Output == nil {
		t.Error("output is nil")
	}
}

func TestRunWorkflowErrors(t *testing.T) {
	a := actiontest.New(t, runWorkflowDefinition, map[string]any{"workflow": "child"})
	if _, _, err := actiontest.Execute(context.Background(), a); err == nil || !strings.Contains(err.Error(), "not available here") {
		t.Errorf("without runner: %v", err)
	}
	failed := errors.New(`workflow child failed: boom`)
	ec := &action.ExecContext{RunWorkflow: func(context.Context, string, map[string]string) (map[string]any, error) { return nil, failed }}
	if _, err := a.Execute(context.Background(), ec); !errors.Is(err, failed) {
		t.Errorf("failure: %v", err)
	}
	empty := actiontest.New(t, runWorkflowDefinition, map[string]any{"workflow": ""})
	if _, err := empty.Execute(context.Background(), ec); err == nil || !strings.Contains(err.Error(), "no workflow given") {
		t.Errorf("empty: %v", err)
	}
	// A cancelled run is reported as cancellation, not as failure of the workflow.
	ctx, cancel := context.WithCancel(context.Background())
	ec.RunWorkflow = func(context.Context, string, map[string]string) (map[string]any, error) {
		cancel()
		return nil, errors.New("workflow child failed: run cancelled")
	}
	if _, err := a.Execute(ctx, ec); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	// A name given by a variable is checked when the action runs (ADR 0032).
	for name, want := range map[string]string{
		"workflows/child.workflow.yaml": `workflow "workflows/child.workflow.yaml" is a path; use the name: child`,
		"Child":                         `invalid workflow name "Child"`,
	} {
		b := actiontest.New(t, runWorkflowDefinition, map[string]any{"workflow": name})
		if _, err := b.Execute(context.Background(), ec); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTargets(t *testing.T) {
	if err := checkTargets([]string{"[a"}); err == nil || err.Error() != `allowedTargets: invalid pattern "[a"` {
		t.Errorf("invalid: %v", err)
	}
	if err := checkTargets([]string{""}); err == nil {
		t.Error("empty pattern accepted")
	}
	if err := checkTargets([]string{"${PATTERN}", "import-*"}); err != nil {
		t.Error(err)
	}
	// Names, not paths (ADR 0032).
	for _, p := range []string{"workflows/*.workflow.yaml", `jobs\daily`, "daily.yaml"} {
		if err := checkTargets([]string{p}); err == nil || !strings.Contains(err.Error(), "is a path; give names with wildcards, e.g. import-*") {
			t.Errorf("%s: %v", p, err)
		}
	}
	patterns := []string{"import-*", "daily"}
	for target, ok := range map[string]bool{
		"import-north":                         true,
		"daily":                                true,
		"export":                               false,
		"workflows/import-north.workflow.yaml": false,
		"import-north.workflow.yaml":           true, // refused as a path when the name is looked up
	} {
		if err := allowed(target, patterns, "workflow"); (err == nil) != ok {
			t.Errorf("%s: %v, want allowed %v", target, err, ok)
		}
	}
	if err := allowed("anything", nil, "workflow"); err != nil {
		t.Error(err)
	}
	// A pattern from a variable is checked when the action runs.
	if err := allowed("import-x", []string{"workflows/*"}, "workflow"); err == nil || !strings.Contains(err.Error(), "is a path") {
		t.Errorf("pattern from a variable: %v", err)
	}
}
