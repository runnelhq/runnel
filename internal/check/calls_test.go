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
name: child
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
name: parent
parameters:
  - { name: TARGET, default: workflows/child.workflow.yaml }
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

func TestResolve(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "x.workflow.yaml")
	for _, tt := range []struct {
		project, caller, path, file, name string
	}{
		{"proj", "proj/workflows/a.workflow.yaml", "workflows/b.workflow.yaml", filepath.Join("proj", "workflows", "b.workflow.yaml"), "workflows/b.workflow.yaml"},
		{"proj", "proj/workflows/a.workflow.yaml", "./workflows/../b.workflow.yaml", filepath.Join("proj", "b.workflow.yaml"), "b.workflow.yaml"},
		{"", filepath.Join("dir", "a.workflow.yaml"), "b.workflow.yaml", filepath.Join("dir", "b.workflow.yaml"), "dir/b.workflow.yaml"},
		{"proj", "a.workflow.yaml", abs, abs, filepath.ToSlash(abs)},
	} {
		file, name := Resolve(tt.project, tt.caller, tt.path)
		if file != tt.file || name != tt.name {
			t.Errorf("Resolve(%q, %q, %q) = %q, %q; want %q, %q", tt.project, tt.caller, tt.path, file, name, tt.file, tt.name)
		}
	}
}

func TestCheckCalls(t *testing.T) {
	dir := project(t, map[string]string{
		"workflows/child.workflow.yaml":  childWorkflow,
		"workflows/a.workflow.yaml":      strings.Replace(parent("      workflow: workflows/b.workflow.yaml"), "name: parent", "name: a", 1),
		"workflows/b.workflow.yaml":      strings.Replace(parent("      workflow: workflows/a.workflow.yaml"), "name: parent", "name: b", 1),
		"workflows/broken.workflow.yaml": "kind: Workflow\nname: [",
		"workflows/parent.workflow.yaml": parent("      workflow: workflows/parent.workflow.yaml"),
	})
	check := func(with string) string {
		t.Helper()
		w, err := model.ParseWorkflow("workflows/parent.workflow.yaml", []byte(parent(with)))
		if err != nil {
			t.Fatal(err)
		}
		var msgs []string
		for _, e := range Calls(w, dir, filepath.Join(dir, "workflows", "parent.workflow.yaml")) {
			msgs = append(msgs, e.Error())
		}
		return strings.Join(msgs, "\n")
	}
	for _, tt := range []struct{ with, want string }{
		{"      workflow: workflows/child.workflow.yaml\n      params: { NAME: x, COUNT: 3 }", ""},
		// Values with variables or expressions are checked when the action runs.
		{"      workflow: workflows/child.workflow.yaml\n      params: { NAME: x, COUNT: \"${N}\", FAIL: \"{{ 1 > 2 }}\" }", ""},
		// A target only known at run time gets a warning unless allowedTargets restricts it.
		{"      workflow: \"workflows/${X}.workflow.yaml\"", `:13:17: warning: action "call": the workflow is only known when the action runs; restrict it with allowedTargets, e.g. [workflows/import-*.workflow.yaml]`},
		{"      workflow: \"workflows/${X}.workflow.yaml\"\n      allowedTargets: [workflows/import-*.workflow.yaml]", ""},
		// Calls stay in the project folder.
		{"      workflow: ../outside.workflow.yaml", `action "call": workflow file ../outside.workflow.yaml lies outside the project folder; only files of the project can be called`},
		{"      workflow: " + filepath.Join(filepath.Dir(dir), "x.workflow.yaml"), "lies outside the project folder"},
		{"      workflow: workflows/child.workflow.yaml", `:13:7: action "call": missing required parameter NAME of workflow workflows/child.workflow.yaml`},
		{"      workflow: workflows/child.workflow.yaml\n      params: { NAME: x, COUNT: many, COLOR: red }",
			`:14:46: action "call": parameter COLOR is not declared by workflow workflows/child.workflow.yaml (declared: NAME, COUNT, FAIL)` + "\n" +
				`workflows/parent.workflow.yaml:14:33: action "call": parameter COUNT (int): "many" is not a whole number`},
		{"      workflow: workflows/none.workflow.yaml", `:13:17: action "call": workflow file workflows/none.workflow.yaml not found`},
		{"      workflow: workflows/broken.workflow.yaml", `workflow file workflows/broken.workflow.yaml has errors; check it with "runnel validate"`},
		{"      workflow: workflows/a.workflow.yaml", ""}, // a and b call each other, but not parent
		{"      workflow: workflows/parent.workflow.yaml", `action "call": the workflow calls itself (parent → parent)`},
	} {
		got := check(tt.with)
		if tt.want == "" && got != "" || !strings.Contains(got, tt.want) {
			t.Errorf("%s:\n got %s\nwant %s", tt.with, got, tt.want)
		}
	}
	w, _ := model.ParseWorkflow("workflows/a.workflow.yaml", []byte(strings.Replace(parent("      workflow: workflows/b.workflow.yaml"), "name: parent", "name: a", 1)))
	if errs := Calls(w, dir, filepath.Join(dir, "workflows", "a.workflow.yaml")); len(errs) != 1 || !strings.Contains(errs[0].Error(), "(a → b → a)") {
		t.Errorf("a → b → a: %v", errs)
	}
}
