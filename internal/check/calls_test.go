package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
)

const childWorkflow = `kind: Workflow
apiVersion: runnel/v1
parameters:
  - { name: NAME, required: true }
  - { name: COUNT, type: int, default: "1" }
  - { name: FAIL, type: bool, default: "false" }
outputs:
  - { name: GREETING, value: "Hello {{ params.NAME }}" }
  - { name: DOUBLE, type: int, value: "{{ params.COUNT * 2 }}" }
actions:
  - { id: start, type: core.start }
  - { id: greet, type: core.log, with: { message: "Hello {{ params.NAME }}" } }
  - { id: stop, type: core.abort, with: { message: "child gave up" } }
links:
  - { from: start, to: greet }
  - { from: greet, to: stop, when: "{{ params.FAIL }}" }
`

// project writes a project with the given workflow files (name → content) and returns its folder.
func project(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["project.yaml"] = "kind: Project\napiVersion: runnel/v1\nname: test\n"
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func parent(with string) string {
	return `kind: Workflow
apiVersion: runnel/v1
parameters:
  - { name: TARGET, default: child }
outputs:
  - { name: RESULT, value: "{{ results.call.output.GREETING }} / {{ results.call.output.DOUBLE + 1 }}" }
actions:
  - { id: start, type: core.start }
  - id: call
    type: core.run-workflow
    with:
` + with + `
links:
  - { from: start, to: call }
`
}

func TestCheckCalls(t *testing.T) {
	dir := project(t, map[string]string{
		"workflows/child.workflow.yaml":  childWorkflow,
		"workflows/a.workflow.yaml":      parent("      workflow: b"),
		"workflows/b.workflow.yaml":      parent("      workflow: a"),
		"workflows/broken.workflow.yaml": "kind: Workflow\nname: [",
		"workflows/parent.workflow.yaml": parent("      workflow: parent"),
		"lib/deep/via.workflow.yaml":     parent("      workflow: parent"),
		"pipelines/count.pipeline.yaml":  "kind: Pipeline\napiVersion: runnel/v1\nparameters:\n  - { name: N, required: true }\ntransforms:\n  - { id: rows, type: core.generate-rows, with: { count: 1 } }\n",
	})
	blocks, err := model.ScanProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	check := func(with string) string {
		t.Helper()
		w, err := model.ParseWorkflow("workflows/parent.workflow.yaml", []byte(parent(with)))
		if err != nil {
			t.Fatal(err)
		}
		var msgs []string
		for _, e := range Calls(w, blocks, filepath.Join(dir, "workflows", "parent.workflow.yaml")) {
			msgs = append(msgs, e.Error())
		}
		return strings.Join(msgs, "\n")
	}
	for _, tt := range []struct{ with, want string }{
		{"      workflow: child\n      params: { NAME: x, COUNT: 3 }", ""},
		// Values with variables or expressions are checked when the action runs.
		{"      workflow: child\n      params: { NAME: x, COUNT: \"${N}\", FAIL: \"{{ 1 > 2 }}\" }", ""},
		// A target only known at run time gets a warning unless allowedTargets restricts it.
		{"      workflow: \"import-${X}\"", `:12:17: warning: action "call": the workflow is only known when the action runs; restrict it with allowedTargets, e.g. [import-*]`},
		{"      workflow: \"import-${X}\"\n      allowedTargets: [import-*]", ""},
		// Names, not paths (ADR 0032).
		{"      workflow: workflows/child.workflow.yaml", `:12:17: action "call": workflow "workflows/child.workflow.yaml" is a path; use the name: child`},
		{"      workflow: ../outside.workflow.yaml", `workflow "../outside.workflow.yaml" is a path; use the name: outside`},
		{"      workflow: Child", `invalid workflow name "Child" (lowercase letters, digits and -, starting with a letter)`},
		{"      workflow: child", `:12:7: action "call": missing required parameter NAME of workflow child`},
		{"      workflow: child\n      params: { NAME: x, COUNT: many, COLOR: red }",
			`:13:46: action "call": parameter COLOR is not declared by workflow child (declared: NAME, COUNT, FAIL)` + "\n" +
				`workflows/parent.workflow.yaml:13:33: action "call": parameter COUNT (int): "many" is not a whole number`},
		{"      workflow: chld", `:12:17: action "call": unknown workflow "chld" (did you mean "child"?)`},
		{"      workflow: count", `:12:17: action "call": unknown workflow "count" (count is a pipeline)`},
		{"      workflow: broken", `workflow broken has errors; check it with "runnel validate"`},
		{"      workflow: a", ""}, // a and b call each other, but not parent
		{"      workflow: parent", `action "call": the workflow calls itself (parent → parent)`},
		{"      workflow: via", `action "call": the workflow calls itself (parent → via → parent)`},
	} {
		got := check(tt.with)
		if tt.want == "" && got != "" || !strings.Contains(got, tt.want) {
			t.Errorf("%s:\n got %s\nwant %s", tt.with, got, tt.want)
		}
	}
	w, _ := model.ParseWorkflow("workflows/a.workflow.yaml", []byte(parent("      workflow: b")))
	if errs := Calls(w, blocks, filepath.Join(dir, "workflows", "a.workflow.yaml")); len(errs) != 1 || !strings.Contains(errs[0].Error(), "(a → b → a)") {
		t.Errorf("a → b → a: %v", errs)
	}
	// Pipelines by name, with their parameters; a workflow name is not a pipeline.
	call := func(with string) string {
		t.Helper()
		src := strings.Replace(parent(with), "core.run-workflow", "core.run-pipeline", 1)
		w, err := model.ParseWorkflow("workflows/parent.workflow.yaml", []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		return Calls(w, blocks, filepath.Join(dir, "workflows", "parent.workflow.yaml")).Error()
	}
	for with, want := range map[string]string{
		"      pipeline: count\n      params: { N: 1 }": "",
		"      pipeline: count":                         `action "call": missing required parameter N of pipeline count`,
		"      pipeline: child":                         `action "call": unknown pipeline "child" (child is a workflow)`,
		"      pipeline: pipelines/count.pipeline.yaml": `action "call": pipeline "pipelines/count.pipeline.yaml" is a path; use the name: count`,
	} {
		if got := call(with); want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s:\n got %s\nwant %s", with, got, want)
		}
	}
	// Without the building blocks (the folder cannot be walked) only the names are checked.
	w, _ = model.ParseWorkflow("workflows/parent.workflow.yaml", []byte(parent("      workflow: missing")))
	if errs := Calls(w, nil, ""); len(errs) != 0 {
		t.Errorf("without blocks: %v", errs)
	}
}
