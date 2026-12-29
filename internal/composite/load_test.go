package composite

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/model"
)

// project writes files (relative paths with "/"; ".action.yaml" files get apiVersion
// and kind) into a new project folder and returns its building blocks.
func project(t testing.TB, files map[string]string) *model.Blocks {
	t.Helper()
	dir := t.TempDir()
	files["project.yaml"] = "apiVersion: runnel/v1\nkind: Project\nname: p\n"
	for name, text := range files {
		if strings.HasSuffix(name, model.ActionEnding) {
			text = "apiVersion: runnel/v1\nkind: Action\n" + text
		}
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	blocks, err := model.ScanProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	return blocks
}

func TestLoad(t *testing.T) {
	blocks := project(t, map[string]string{
		"actions/greet.action.yaml": greet,
		// calls one with errors
		"actions/outer.action.yaml": `label: Outer
actions:
  - { id: start, type: core.start }
  - { id: b, type: project.bad }
links:
  - { from: start, to: b }
`,
		"bad.action.yaml": `label: Bad
actions:
  - { id: start, type: core.start }
  - { id: x, type: core.nothing }
links:
  - { from: start, to: x }
`,
		"x/a.action.yaml":     "label: A\nactions:\n  - { id: start, type: core.start }\n  - { id: b, type: project.b }\nlinks:\n  - { from: start, to: b }\n",
		"x/b.action.yaml":     "label: B\nactions:\n  - { id: start, type: core.start }\n  - { id: a, type: project.a }\nlinks:\n  - { from: start, to: a }\n",
		"y/greet.action.yaml": greet, // duplicate name
		"paths.action.yaml": `label: Paths
actions:
  - { id: start, type: core.start }
  - { id: r, type: file.read, with: { path: "C:/temp/a.txt" } }
links:
  - { from: start, to: r }
`,
		"broken.action.yaml": "label: [\n",
	})
	reg, errs, err := Load(actions.Builtin(), blocks)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range errs {
		got = append(got, strings.TrimPrefix(e.Error(), filepath.ToSlash(blocks.Dir)+"/"))
	}
	want := []string{ // file, then parts of the message
		`actions/greet.action.yaml: action name "greet" is also used by y/greet.action.yaml`,
		`actions/outer.action.yaml:6:7: action "b" (project.bad): the composite action project.bad cannot be used because of errors in`,
		`bad.action.yaml:6:20: action "x": unknown action type "core.nothing"`,
		`broken.action.yaml:`,
		`paths.action.yaml:6:45: warning: action "r": field "path": fixed path "C:/temp/a.txt" leaves the project folder; this breaks when the action moves into a plugin`,
		`x/a.action.yaml:6:20: project.a calls itself: project.a → project.b → project.a`,
		`y/greet.action.yaml: action name "greet" is also used by actions/greet.action.yaml`,
	}
	if len(got) != len(want) {
		t.Fatalf("problems:\n%s", strings.Join(got, "\n"))
	}
	for i, w := range want {
		if !strings.HasPrefix(got[i], w) {
			t.Errorf("problem %d:\n got %s\nwant %s…", i, got[i], w)
		}
	}
	for typ, usable := range map[string]bool{"project.paths": true, "project.bad": false, "project.outer": false, "project.a": false, "project.b": false} {
		def, ok := reg.Lookup(typ)
		if !ok {
			t.Errorf("%s is missing", typ)
			continue
		}
		if _, err := def.New(nil); (err == nil) != usable {
			t.Errorf("%s: New = %v, want usable %v", typ, err, usable)
		}
	}
	if _, ok := reg.Lookup("project.greet"); ok {
		t.Error("project.greet with a duplicate name is in the registry")
	}
}

// BenchmarkLoad measures building the registry of a project with ten composite
// actions, five of which call another; this happens for each prepared run.
func BenchmarkLoad(b *testing.B) {
	files := map[string]string{}
	for i := range 5 {
		files["actions/g"+strconv.Itoa(i)+".action.yaml"] = greet
		files["actions/o"+strconv.Itoa(i)+".action.yaml"] = "label: Outer\nactions:\n  - { id: start, type: core.start }\n  - { id: g, type: project.g" +
			strconv.Itoa(i) + ", with: { name: x } }\nlinks:\n  - { from: start, to: g }\n"
	}
	blocks := project(b, files)
	base := actions.Builtin()
	b.ReportAllocs()
	for b.Loop() {
		if _, errs, err := Load(base, blocks); err != nil || len(errs) > 0 {
			b.Fatal(err, errs)
		}
	}
}

// An internal composite action can be used by the composite actions of the project;
// one of a plugin may use only the internal ones of its plugin.
func TestLoadInternal(t *testing.T) {
	blocks := project(t, map[string]string{
		"helper.action.yaml": "label: Helper\ninternal: true\nactions:\n  - { id: start, type: core.start }\n",
		"user.action.yaml":   "label: User\nactions:\n  - { id: start, type: core.start }\n  - { id: h, type: project.helper }\nlinks:\n  - { from: start, to: h }\n",
	})
	reg, errs, err := Load(actions.Builtin(), blocks)
	if err != nil || len(errs) > 0 {
		t.Fatal(err, errs)
	}
	if d, _ := reg.Descriptor("project.helper"); !d.Internal {
		t.Errorf("descriptor %+v", d)
	}
	if d, _ := reg.Descriptor("project.user"); d.Internal {
		t.Errorf("descriptor %+v", d)
	}
	all, _, err := blocks.LoadCompositeActions()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(c *model.CompositeAction) bool { return c.Name == "user" })
	got := check(all[i], reg, Origin{Namespace: "tax", Source: InPlugin})
	if len(got) != 2 || !strings.Contains(got.Error(), "project.helper is internal; only composite actions of the project can use it") ||
		!strings.Contains(got.Error(), "type project.helper is not allowed in a composite action of a plugin; a plugin does not depend on the project") {
		t.Errorf("errors %v", got)
	}
}

// The state belongs to the project: its composite actions may use it, those of a plugin not.
func TestLoadState(t *testing.T) {
	blocks := project(t, map[string]string{
		"since.action.yaml": "label: Since\nactions:\n  - { id: start, type: core.start }\n  - { id: get, type: core.get-state, with: { key: k } }\n" +
			"  - { id: set, type: core.set-state, with: { key: k, value: x } }\nlinks:\n  - { from: start, to: get }\n  - { from: get, to: set }\n",
	})
	reg, errs, err := Load(actions.Builtin(), blocks)
	if err != nil || len(errs) > 0 {
		t.Fatal(err, errs)
	}
	all, _, err := blocks.LoadCompositeActions()
	if err != nil {
		t.Fatal(err)
	}
	got := check(all[0], reg, Origin{Namespace: "tax", Source: InPlugin})
	if len(got) != 2 || !strings.Contains(got.Error(), "type core.get-state is not allowed in a composite action of a plugin; the state belongs to the project") ||
		!strings.Contains(got.Error(), "type core.set-state is not allowed") {
		t.Errorf("errors %v", got)
	}
}

// TestLoadReach: a composite action acts outside the run if a step of its content does,
// also through other composite actions; one used twice stays inside.
func TestLoadReach(t *testing.T) {
	with := map[string]string{"core.log": "{ message: hi }", "file.read": "{ path: a.txt }", "core.run-workflow": "{ workflow: w }"}
	step := func(label string, types ...string) string {
		s := "label: " + label + "\nactions:\n  - { id: start, type: core.start }\n"
		links := ""
		for i, typ := range types {
			id := "s" + strconv.Itoa(i)
			s += "  - { id: " + id + ", type: " + typ + ", with: " + cmp.Or(with[typ], "{}") + " }\n"
			links += "  - { from: start, to: " + id + " }\n"
		}
		return s + "links:\n" + links
	}
	blocks := project(t, map[string]string{
		"log.action.yaml":   step("Log", "core.log"),
		"twice.action.yaml": step("Twice", "project.log", "project.log"),
		"read.action.yaml":  step("Read", "file.read"),
		"outer.action.yaml": step("Outer", "project.twice", "project.read"),
		"call.action.yaml":  step("Call", "core.run-workflow"),
	})
	reg, errs, err := Load(actions.Builtin(), blocks)
	if err != nil || len(errs) > 0 {
		t.Fatal(err, errs)
	}
	for typ, external := range map[string]bool{"project.log": false, "project.twice": false, "project.read": true, "project.outer": true, "project.call": true} {
		d, ok := reg.Lookup(typ)
		if !ok || d.Reach.External() != external {
			t.Errorf("%s: external %v, want %v", typ, d.Reach.External(), external)
		}
	}
}
