package plugin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/paths"
	"github.com/runnelhq/runnel/internal/plugin/plugintest"
	"github.com/runnelhq/runnel/internal/plugintrust"
)

// hello is a composite action of the plugin greet: its code is a file in the folder of
// the plugin (ADR 0034).
const hello = `apiVersion: runnel/v1
kind: Action
label: Hello
with:
  name: { required: true }
outputs:
  text: { value: "{{ results.say.output.text }}" }
actions:
  - { id: start, type: core.start }
  - { id: say, type: core.script, with: { file: scripts/hello.js, params: { name: "{{ with.name }}" } } }
links:
  - { from: start, to: say }
`

// blockProject writes a project with the plugin greet without a program and the given
// files below its folder; it returns the project folder and a store of approvals.
func blockProject(t *testing.T, files map[string]string) (string, plugintrust.Store) {
	t.Helper()
	return pluginFolder(t, "greet", "", files)
}

// pluginFolder writes a project with the plugin name (namespace name, the program exe if
// not empty) and the given files below its folder.
func pluginFolder(t *testing.T, name, exe string, files map[string]string) (string, plugintrust.Store) {
	t.Helper()
	dir := t.TempDir()
	head := "kind: Plugin\napiVersion: runnel/v1\nversion: 1.0.0\nnamespace: " + name + "\n"
	if exe != "" {
		head += "executable: '" + exe + "'\n"
	}
	all := map[string]string{
		"project.yaml": "kind: Project\napiVersion: runnel/v1\nname: demo\n",
		"plugins/" + name + "/" + name + ".plugin.yaml": head,
	}
	for file, text := range files {
		all["plugins/"+name+"/"+file] = text
	}
	for name, text := range all {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	store := plugintrust.Store{User: filepath.Join(t.TempDir(), "trusted.json")}
	return dir, store
}

func trust(t *testing.T, dir string, store plugintrust.Store) {
	t.Helper()
	trustPlugin(t, dir, "greet", store)
}

func trustPlugin(t *testing.T, dir, name string, store plugintrust.Store) {
	t.Helper()
	hash, err := plugintrust.Hash(filepath.Join(dir, "plugins", name))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Trust(dir, name, "1.0.0", hash, false, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// runUse runs a workflow with the step g of type typ and the configuration with (YAML).
func runUse(t *testing.T, dir string, store plugintrust.Store, typ, with string) workflow.Result {
	t.Helper()
	reg, errs := Actions(context.Background(), actions.Builtin(), dir, nil, store)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	w, err := model.ParseWorkflow("use.workflow.yaml", []byte("apiVersion: runnel/v1\nkind: Workflow\n"+
		"outputs:\n  - { name: text, value: \"{{ results.g.output.text }}\" }\n"+
		"actions:\n  - { id: start, type: core.start }\n  - { id: g, type: "+typ+", with: "+with+" }\nlinks:\n  - { from: start, to: g }\n"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := workflow.Prepare(w, workflow.Options{Registry: reg})
	if err != nil {
		t.Fatal(err)
	}
	return r.Run(paths.WithBase(context.Background(), dir))
}

// A plugin without a program brings its composite actions as <namespace>.<name>: only
// once trusted, without starting a process; their code files are those of the plugin.
func TestPluginBlocks(t *testing.T) {
	dir, store := blockProject(t, map[string]string{
		"actions/hello.action.yaml": hello,
		"scripts/hello.js":          "return { text: 'hello ' + params.name }\n",
	})
	// A script of the same name in the project is not the one of the plugin.
	if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "scripts", "hello.js"), []byte("return { text: 'project' }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	reg, errs := Actions(context.Background(), actions.Builtin(), dir, nil, store)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if _, ok := reg.Descriptor("greet.hello"); ok {
		t.Error("a composite action of a plugin that is not trusted is known")
	}
	if h := reg.Hint("greet.hello"); !strings.Contains(h, `plugin "greet" is not trusted`) {
		t.Errorf("not trusted: %q", h)
	}

	trust(t, dir, store)
	Forget(&model.Plugin{Dir: filepath.Join(dir, "plugins", "greet")})
	reg, _ = Actions(context.Background(), actions.Builtin(), dir, nil, store)
	d, ok := reg.Descriptor("greet.hello")
	if !ok || d.Plugin != "greet" || d.Label != "Hello" || d.File != "plugins/greet/actions/hello.action.yaml" {
		t.Fatalf("descriptor %+v", d)
	}
	res := runUse(t, dir, store, "greet.hello", "{ name: Ada }")
	if res.Status != workflow.Succeeded || res.Outputs["text"] != "hello Ada" {
		t.Fatalf("run: %+v", res)
	}
	p := &model.Plugin{Name: "greet", Namespace: "greet", Dir: filepath.Join(dir, "plugins", "greet")}
	if desc, hint := Types(context.Background(), dir, p, store); hint != "" || len(desc.Actions) != 1 || desc.Actions[0].Type != "greet.hello" {
		t.Errorf("types %+v %q", desc, hint)
	}
	if _, ok := Blocks(actions.Builtin(), dir, store).Lookup("greet.hello"); !ok {
		t.Error("Blocks without the composite action")
	}

	// A change of a file of the plugin ends the approval.
	if err := os.WriteFile(filepath.Join(dir, "plugins", "greet", "scripts", "hello.js"), []byte("return { text: 'changed' }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reg, _ = Actions(context.Background(), actions.Builtin(), dir, nil, store)
	if h := reg.Hint("greet.hello"); !strings.Contains(h, "changed since it was trusted") {
		t.Errorf("changed: %q", h)
	}
}

// Composite actions of plugins may use the built-in types and those of their plugin
// only; their code stays in the folder of the plugin (ADR 0034, section 6).
func TestPluginBlocksRefused(t *testing.T) {
	step := func(typ, with string) string {
		return "apiVersion: runnel/v1\nkind: Action\nlabel: X\nactions:\n  - { id: start, type: core.start }\n" +
			"  - { id: s, type: " + typ + ", with: " + with + " }\nlinks:\n  - { from: start, to: s }\n"
	}
	dir, store := blockProject(t, map[string]string{
		"actions/run.action.yaml":     step("core.run-workflow", "{ workflow: other }"),
		"actions/project.action.yaml": step("project.thing", "{}"),
		"actions/other.action.yaml":   step("iban.check", "{}"),
		"actions/outside.action.yaml": step("core.script", "{ file: ../../scripts/x.js }"),
		"actions/dynamic.action.yaml": "apiVersion: runnel/v1\nkind: Action\nlabel: X\nwith:\n  f: {}\nactions:\n  - { id: start, type: core.start }\n" +
			"  - { id: s, type: core.script, with: { file: \"{{ with.f }}\" } }\nlinks:\n  - { from: start, to: s }\n",
		"actions/fine.action.yaml": step("greet.log", "{}"),
		"actions/log.action.yaml":  step("core.log", "{ message: hi }"),
		"sub/fine.action.yaml":     step("core.log", "{ message: twice }"),
	})
	trust(t, dir, store)
	reg, errs := Actions(context.Background(), actions.Builtin(), dir, nil, store)
	got := errs.Error()
	for _, want := range []string{
		`run.action.yaml:6:20: action "s": type core.run-workflow is not allowed in a composite action of a plugin; its names mean files of a project`,
		`project.action.yaml:6:20: action "s": type project.thing is not allowed in a composite action of a plugin; a plugin does not depend on the project`,
		`other.action.yaml:6:20: action "s": type iban.check is not allowed in a composite action of a plugin; it may use the built-in types and those of its own plugin (greet.*)`,
		`outside.action.yaml:6:47: action "s": field "file": code file "../../scripts/x.js" leaves the folder of the plugin`,
		`dynamic.action.yaml:8:47: action "s": field "file": the code file of a composite action of a plugin must be fixed`,
		`plugins/greet/actions/fine.action.yaml: action name "fine" is also used by sub/fine.action.yaml; names must be unique per kind in the plugin`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if _, ok := reg.Lookup("greet.log"); !ok {
		t.Error("a composite action without errors is missing")
	}
	if d, ok := reg.Lookup("greet.run"); !ok {
		t.Error("a composite action with errors is missing")
	} else if _, err := d.New(nil); err == nil || !strings.Contains(err.Error(), "cannot be used because of errors in") {
		t.Errorf("broken: %v", err)
	}
}

// A plugin with a program and composite actions: they may use the types of its program;
// the same type from the program and from a file is an error at the file.
func TestPluginBlocksWithProgram(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(plugintest.ModeEnv, "normal")
	use := "apiVersion: runnel/v1\nkind: Action\nlabel: Twice\nactions:\n  - { id: start, type: core.start }\n" +
		"  - { id: e, type: demo.echo, with: { text: hi } }\nlinks:\n  - { from: start, to: e }\n"
	dir, store := pluginFolder(t, "demo", exe, map[string]string{
		"actions/twice.action.yaml": use,
		"actions/echo.action.yaml":  strings.Replace(use, "Twice", "Echo", 1),
	})
	trustPlugin(t, dir, "demo", store)
	reg, errs := Actions(context.Background(), actions.Builtin(), dir, nil, store)
	if len(errs) != 1 || !strings.Contains(errs.Error(), `echo.action.yaml:1:1: the program of plugin "demo" offers the action demo.echo too; rename the file or the action of the program`) {
		t.Errorf("errors %v", errs)
	}
	if d, ok := reg.Descriptor("demo.echo"); !ok || d.Description != "Returns its text" {
		t.Errorf("demo.echo is not the one of the program: %+v", d)
	}
	if d, ok := reg.Descriptor("demo.twice"); !ok || d.Plugin != "demo" {
		t.Errorf("demo.twice: %+v", d)
	}
}

// Uses reads what the composite actions of a plugin use from their files, without an
// approval and without starting anything (S129b).
func TestPluginUses(t *testing.T) {
	dir, _ := blockProject(t, map[string]string{"actions/hello.action.yaml": hello})
	p := &model.Plugin{Name: "greet", Namespace: "greet", Dir: filepath.Join(dir, "plugins", "greet")}
	u, ok, err := Uses(p, actions.Builtin())
	if err != nil || !ok || strings.Join(u.Types, ",") != "core.script,core.start" || strings.Join(u.Highlighted, ",") != "core.script" {
		t.Errorf("uses %+v %v %v", u, ok, err)
	}

	dir, _ = blockProject(t, nil)
	p.Dir = filepath.Join(dir, "plugins", "greet")
	if _, ok, err := Uses(p, actions.Builtin()); ok || err != nil {
		t.Errorf("without composite actions: %v %v", ok, err)
	}
}
