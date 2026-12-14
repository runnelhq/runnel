package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

const greetAction = "apiVersion: runnel/v1\nkind: Action\nlabel: Greet\nwith:\n  name: { required: true }\n" +
	"outputs:\n  text: { value: \"hello {{ with.name }}\" }\nactions:\n  - { id: start, type: core.start }\n" +
	"  - { id: say, type: core.log, with: { message: \"hello {{ with.name }}\" } }\nlinks:\n  - { from: start, to: say }\n"

// A composite action of the project (ADR 0034) is found by its ending, checked by
// runnel validate, runs as project.<name> and is described by runnel catalog.
func TestCompositeActionInProject(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "project.yaml", "apiVersion: runnel/v1\nkind: Project\nname: demo\n")
	writeProjectFile(t, dir, "actions/greet.action.yaml", greetAction)
	use := writeProjectFile(t, dir, "workflows/use.workflow.yaml", "kind: Workflow\napiVersion: runnel/v1\n"+
		"outputs:\n  - { name: TEXT, value: \"{{ results.g.output.text }}\" }\n"+
		"actions:\n  - { id: start, type: core.start }\n  - { id: g, type: project.greet, with: { name: World } }\n"+
		"links:\n  - { from: start, to: g }\n")

	code, out, errOut := run(t, "validate", dir)
	if code != 0 || !strings.Contains(out, "1 workflow file and 1 action file checked: 0 errors, 0 warnings") {
		t.Fatalf("validate: exit %d, %s%s", code, out, errOut)
	}
	code, out, errOut = run(t, "run", "-v", "--history", "none", use)
	if code != 0 || !strings.Contains(out, "[g] say: hello World") || !strings.Contains(out, `output TEXT = "hello World"`) {
		t.Fatalf("run: exit %d, %s%s", code, out, errOut)
	}
	t.Chdir(filepath.Join(dir, "workflows"))
	code, out, _ = run(t, "catalog", "project.greet")
	if code != 0 || !strings.Contains(out, "action project.greet – Greet") {
		t.Errorf("catalog: exit %d, %s", code, out)
	}

	// Problems are reported at the file of the composite action and at the caller.
	writeProjectFile(t, dir, "actions/greet.action.yaml", strings.Replace(greetAction, "core.log", "core.nothing", 1))
	code, out, _ = run(t, "validate", dir)
	for _, want := range []string{
		`actions/greet.action.yaml:10:22: error: action "say": unknown action type "core.nothing"`,
		`workflows/use.workflow.yaml:7:43: error: action "g" (project.greet): the composite action project.greet cannot be used because of errors in`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if code != 1 {
		t.Errorf("exit %d", code)
	}

	// Without a project, a composite action cannot be used.
	lone := writeProjectFile(t, t.TempDir(), "greet.action.yaml", greetAction)
	if code, out, _ := run(t, "validate", lone); code != 1 || !strings.Contains(out, "a composite action needs a project") {
		t.Errorf("without project: exit %d, %s", code, out)
	}
}

// An internal composite action (internal: true) can be used by the composite actions of
// the project, not by its workflows, and is left out of the list of runnel catalog.
func TestInternalCompositeAction(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "project.yaml", "apiVersion: runnel/v1\nkind: Project\nname: demo\n")
	writeProjectFile(t, dir, "actions/greet.action.yaml", strings.Replace(greetAction, "label: Greet\n", "label: Greet\ninternal: true\n", 1))
	writeProjectFile(t, dir, "actions/hello.action.yaml", "apiVersion: runnel/v1\nkind: Action\nlabel: Hello\n"+
		"actions:\n  - { id: start, type: core.start }\n  - { id: g, type: project.greet, with: { name: World } }\n"+
		"links:\n  - { from: start, to: g }\n")
	ok := writeProjectFile(t, dir, "workflows/ok.workflow.yaml", "kind: Workflow\napiVersion: runnel/v1\n"+
		"actions:\n  - { id: start, type: core.start }\n  - { id: h, type: project.hello }\nlinks:\n  - { from: start, to: h }\n")
	code, out, errOut := run(t, "run", "-v", "--history", "none", ok)
	if code != 0 || !strings.Contains(out, "[h] g: say: hello World") {
		t.Fatalf("run: exit %d, %s%s", code, out, errOut)
	}

	bad := writeProjectFile(t, dir, "workflows/bad.workflow.yaml", "kind: Workflow\napiVersion: runnel/v1\n"+
		"actions:\n  - { id: start, type: core.start }\n  - { id: g, type: project.greet, with: { name: x } }\n"+
		"links:\n  - { from: start, to: g }\n")
	const want = `action "g": project.greet is internal; only composite actions of the project can use it`
	code, out, _ = run(t, "validate", dir)
	if code != 1 || !strings.Contains(out, "workflows/bad.workflow.yaml:5:20: error: "+want) {
		t.Errorf("validate: exit %d, %s", code, out)
	}
	if code, out, errOut := run(t, "run", bad); code == 0 || !strings.Contains(out+errOut, want) {
		t.Errorf("run: exit %d, %s%s", code, out, errOut)
	}

	t.Chdir(dir)
	code, out, _ = run(t, "catalog")
	if code != 0 || strings.Contains(out, "project.greet") || !strings.Contains(out, "project.hello") {
		t.Errorf("catalog: exit %d, %s", code, out)
	}
	code, out, _ = run(t, "catalog", "project.greet")
	if code != 0 || !strings.Contains(out, "project.greet is internal") {
		t.Errorf("catalog project.greet: exit %d, %s", code, out)
	}
}
