package check

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
)

func TestStateKeys(t *testing.T) {
	dir := t.TempDir()
	for name, keys := range map[string][]string{"a": {"shared", "own"}, "b": {"shared", "own-b", "${KEY}"}, "c": {"twice", "twice", "${KEY}", "x.{{ row }}"}} {
		text := "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n"
		for i, key := range keys {
			text += "  - { id: s" + string(rune('0'+i)) + `, type: core.set-state, with: { key: "` + key + `", value: 1 } }` + "\n"
		}
		if err := os.WriteFile(filepath.Join(dir, name+".workflow.yaml"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Keys in values count too (S166).
	for _, name := range []string{"v", "w"} {
		text := "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n" +
			"  - { id: s, type: core.set-state, with: { values: [{ key: only-" + name + ", value: 1 }, { key: listed, value: 1 }] } }\n"
		if err := os.WriteFile(filepath.Join(dir, name+".workflow.yaml"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// So do composite actions of the project (S165).
	remember := "kind: Action\napiVersion: runnel/v1\nlabel: Remember\nactions:\n  - { id: s, type: core.set-state, with: { key: own, value: 1 } }\n"
	if err := os.WriteFile(filepath.Join(dir, "remember.action.yaml"), []byte(remember), 0o600); err != nil {
		t.Fatal(err)
	}
	blocks, err := model.ScanProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := StateKeys(blocks)
	want := []string{
		`state "listed" is also set by w.workflow.yaml; a key belongs to the whole project, so they replace each other's value`,
		`state "listed" is also set by v.workflow.yaml; a key belongs to the whole project, so they replace each other's value`,
		`state "own" is also set by remember.action.yaml; a key belongs to the whole project, so they replace each other's value`,
		`state "own" is also set by a.workflow.yaml; a key belongs to the whole project, so they replace each other's value`,
		`state "shared" is also set by b.workflow.yaml; a key belongs to the whole project, so they replace each other's value`,
		`state "shared" is also set by a.workflow.yaml; a key belongs to the whole project, so they replace each other's value`,
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i, e := range got {
		if e.Msg != want[i] || e.Severity != model.SeverityWarning || e.Pos.Line < 5 || e.Pos.Line > 6 {
			t.Errorf("%d: %+v, want %q", i, e, want[i])
		}
	}
	if StateKeys(nil) != nil {
		t.Error("without a project")
	}
}

func TestStateUses(t *testing.T) {
	dir := t.TempDir()
	text := "kind: Workflow\napiVersion: runnel/v1\nactions:\n" +
		"  - { id: get, type: core.get-state, with: { values: [{ name: a, key: one, type: int }, { name: b, key: \"load.{{ row.table }}\" }] } }\n" +
		"  - { id: set, type: core.set-state, with: { key: \"${ENV}.x.{{ row }}\", value: 1 } }\n" +
		"  - { id: log, type: core.log, with: { message: hi } }\n"
	if err := os.WriteFile(filepath.Join(dir, "a.workflow.yaml"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	blocks, err := model.ScanProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	uses := StateUses(blocks)
	if len(uses) != 3 {
		t.Fatalf("got %+v", uses)
	}
	for i, want := range []struct {
		step, typ     string
		set, computed bool
		fits, not     string
	}{
		{"get", "int", false, false, "one", "one.x"},
		{"get", "", false, true, "load.customers", "loadXcustomers"},
		{"set", "", true, true, "prod.x.1", "prod.y.1"},
	} {
		u := uses[i]
		if u.File != "a.workflow.yaml" || u.Step != want.step || u.Type != want.typ || u.Set != want.set || u.Computed != want.computed ||
			!u.Matches(want.fits) || u.Matches(want.not) {
			t.Errorf("%d: %+v", i, u)
		}
	}
}

func TestUsesState(t *testing.T) {
	const workflow = "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - "
	const pipeline = "kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n  - "
	files := map[string]string{
		"get.workflow.yaml":       workflow + "{ id: a, type: core.get-state, with: { key: k } }\n",
		"set.workflow.yaml":       workflow + "{ id: a, type: core.set-state, with: { key: k, value: 1 } }\n",
		"plain.workflow.yaml":     workflow + "{ id: a, type: core.log, with: { message: core.set-state } }\n",
		"calls.workflow.yaml":     workflow + "{ id: a, type: core.run-pipeline, with: { pipeline: executes } }\n",
		"dynamic.workflow.yaml":   workflow + "{ id: a, type: core.run-workflow, with: { workflow: \"${NAME}\" } }\n",
		"dynamic-p.workflow.yaml": workflow + "{ id: a, type: core.run-pipeline, with: { pipeline: \"{{ params.P }}\" } }\n",
		"block.workflow.yaml":     workflow + "{ id: a, type: project.mark }\n",
		"circle.workflow.yaml":    workflow + "{ id: a, type: core.run-workflow, with: { workflow: circle } }\n",
		"unknown.workflow.yaml":   workflow + "{ id: a, type: core.run-workflow, with: { workflow: missing } }\n",
		"mark.action.yaml":        "kind: Action\napiVersion: runnel/v1\nlabel: Mark\nactions:\n  - { id: a, type: core.set-state, with: { key: k, value: 1 } }\n",
		"executes.pipeline.yaml":  pipeline + "{ id: a, type: core.workflow-executor, with: { workflow: set } }\n",
		"rows.pipeline.yaml":      pipeline + "{ id: a, type: core.generate-rows, with: { count: 1 } }\n",
	}
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	blocks, err := model.ScanProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"get": true, "set": true, "plain": false, "calls": true, "dynamic": true, "dynamic-p": true,
		"block": true, "circle": false, "unknown": false} {
		w, err := model.LoadWorkflow(filepath.Join(dir, name+".workflow.yaml"))
		if err != nil {
			t.Fatal(name, err)
		}
		if got := WorkflowUsesState(w, blocks); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	for name, want := range map[string]bool{"executes": true, "rows": false} {
		p, err := model.LoadPipeline(filepath.Join(dir, name+".pipeline.yaml"))
		if err != nil {
			t.Fatal(name, err)
		}
		if got := PipelineUsesState(p, blocks); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	if WorkflowUsesState(nil, blocks) || PipelineUsesState(nil, nil) {
		t.Error("nothing uses the state")
	}
}
