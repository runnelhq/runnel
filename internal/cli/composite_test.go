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

// A plugin without a program brings composite actions (ADR 0034, S129a): unknown until
// trusted, then checked by runnel validate, run as <namespace>.<name> with code from the
// folder of the plugin, and listed by runnel plugins and runnel catalog.
func TestCompositeActionsOfPlugin(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "project.yaml", "apiVersion: runnel/v1\nkind: Project\nname: demo\n")
	writeProjectFile(t, dir, "plugins/greet/greet.plugin.yaml", "kind: Plugin\napiVersion: runnel/v1\nversion: 1.0.0\nnamespace: greet\n")
	writeProjectFile(t, dir, "plugins/greet/actions/hello.action.yaml", "apiVersion: runnel/v1\nkind: Action\nlabel: Hello\n"+
		"description: Says hello\nwith:\n  name: { required: true }\noutputs:\n  text: { value: \"{{ results.say.output.text }}\" }\n"+
		"actions:\n  - { id: start, type: core.start }\n"+
		"  - { id: say, type: core.script, with: { file: scripts/hello.js, params: { name: \"{{ with.name }}\" } } }\n"+
		"links:\n  - { from: start, to: say }\n")
	writeProjectFile(t, dir, "plugins/greet/scripts/hello.js", "return { text: 'hello ' + params.name }\n")
	use := writeProjectFile(t, dir, "workflows/use.workflow.yaml", "kind: Workflow\napiVersion: runnel/v1\n"+
		"outputs:\n  - { name: TEXT, value: \"{{ results.g.output.text }}\" }\n"+
		"actions:\n  - { id: start, type: core.start }\n  - { id: g, type: greet.hello, with: { name: Ada } }\n"+
		"links:\n  - { from: start, to: g }\n")

	code, out, _ := run(t, "validate", dir)
	if code != 1 || !strings.Contains(out, `use.workflow.yaml:7:20: error: action "g": plugin "greet" is not trusted on this computer`) {
		t.Errorf("validate untrusted: %d\n%s", code, out)
	}
	code, out, _ = run(t, "plugins", dir)
	if !strings.Contains(out, "greet  1.0.0    greet      – (composite actions only)  not trusted") {
		t.Errorf("plugins untrusted: %d\n%s", code, out)
	}
	if code, _, errOut := run(t, "plugins", "trust", dir, "--yes"); code != 0 {
		t.Fatal(errOut)
	}
	if code, out, errOut := run(t, "validate", dir); code != 0 || !strings.Contains(out, "1 workflow file and 1 action file checked: 0 errors") {
		t.Errorf("validate trusted: %d\n%s%s", code, out, errOut)
	}
	code, out, errOut := run(t, "run", "-v", "--history", "none", use)
	if code != 0 || !strings.Contains(out, `output TEXT = "hello Ada"`) {
		t.Fatalf("run: exit %d, %s%s", code, out, errOut)
	}
	if _, out, _ := run(t, "plugins", dir); !strings.Contains(out, "Types of greet:\n  greet.hello  action  Says hello\n") {
		t.Errorf("plugins trusted:\n%s", out)
	}
	t.Chdir(filepath.Join(dir, "workflows"))
	if code, out, _ := run(t, "catalog", "greet.hello"); code != 0 || !strings.Contains(out, "action greet.hello – Hello") {
		t.Errorf("catalog: exit %d, %s", code, out)
	}

	// A type the composite actions of plugins must not use is an error at its file; the
	// changed file needs a new approval.
	writeProjectFile(t, dir, "plugins/greet/actions/hello.action.yaml", "apiVersion: runnel/v1\nkind: Action\nlabel: Hello\n"+
		"actions:\n  - { id: start, type: core.start }\n  - { id: w, type: core.run-workflow, with: { workflow: use } }\n"+
		"links:\n  - { from: start, to: w }\n")
	if code, _, errOut := run(t, "plugins", "trust", dir, "--yes"); code != 0 {
		t.Fatal(errOut)
	}
	code, out, _ = run(t, "validate", dir)
	for _, want := range []string{
		`plugins/greet/actions/hello.action.yaml:6:20: error: action "w": type core.run-workflow is not allowed in a composite action of a plugin`,
		`use.workflow.yaml:7:41: error: action "g" (greet.hello): the composite action greet.hello cannot be used because of errors in`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if code != 1 {
		t.Errorf("exit %d", code)
	}
}

// A pipeline that calls itself is named once, also when runnel starts outside the project.
func TestRunPipelineCallsItself(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "demo/project.yaml", "apiVersion: runnel/v1\nkind: Project\nname: demo\n")
	writeProjectFile(t, dir, "demo/pipelines/main.pipeline.yaml", "apiVersion: runnel/v1\nkind: Pipeline\ntransforms:\n"+
		"  - { id: in, type: core.from-result }\n  - { id: sub, type: core.run-pipeline, with: { pipeline: main } }\n"+
		"  - { id: out, type: core.to-result }\nlinks:\n  - { from: in, to: sub }\n  - { from: sub, to: out }\n")
	t.Chdir(dir)
	code, _, errOut := run(t, "run", "--history", "none", "demo/pipelines/main.pipeline.yaml")
	if code != 2 || !strings.Contains(errOut, `error: transform "sub": pipeline main calls itself (main → main)`) {
		t.Errorf("exit %d, %s", code, errOut)
	}
}
