package yamledit

import (
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
)

const actionSource = `# Greets someone.
apiVersion: runnel/v1
kind: Action
label: Greet
category: demo
with:
  name:
    type: string
    required: true   # always given
  tone: { type: string, enum: [warm, short] }   # how to greet
outputs:
  text:
    value: "{{ results.say.output }}"
actions:
  - id: start
    type: core.start
  - id: say
    type: core.log
    with:
      message: "Hello {{ with.name }}"
links:
  - { from: start, to: say }
`

func editAction(t *testing.T, src string, e WorkflowEdit) string {
	t.Helper()
	out, err := EditAction("greet.action.yaml", []byte(src), e)
	if err != nil {
		t.Fatal(err)
	}
	c, err := model.ReadCompositeAction("greet.action.yaml", out)
	if c == nil {
		t.Fatalf("result cannot be read: %v\n%s", err, out)
	}
	return string(out)
}

// The head of a composite action is changed in place; a missing field is inserted at its
// place in the order of the format (E44b1).
func TestEditActionHead(t *testing.T) {
	for _, c := range []struct {
		name string
		set  WorkflowField
		old  string
		new  string
	}{
		{"label", WorkflowField{Field: "label", Value: "Say hello"}, "label: Greet\n", "label: Say hello\n"},
		{"description", WorkflowField{Field: "description", Value: "Greets someone"},
			"label: Greet\n", "label: Greet\ndescription: Greets someone\n"},
		{"internal", WorkflowField{Field: "internal", Value: true}, "category: demo\n", "category: demo\ninternal: true\n"},
		{"category removed", WorkflowField{Field: "category", Value: nil}, "category: demo\n", ""},
		{"errors", WorkflowField{Field: "errors", Value: "Fails when the log fails."},
			"    value: \"{{ results.say.output }}\"\n", "    value: \"{{ results.say.output }}\"\nerrors: Fails when the log fails.\n"},
		{"example", WorkflowField{Field: "example", Value: "type: project.greet\nwith:\n  name: Ada\n"},
			"    value: \"{{ results.say.output }}\"\n",
			"    value: \"{{ results.say.output }}\"\nexample: |\n  type: project.greet\n  with:\n    name: Ada\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(actionSource, c.old) {
				t.Fatalf("test source has no %q", c.old)
			}
			want := strings.Replace(actionSource, c.old, c.new, 1)
			if got := editAction(t, actionSource, WorkflowEdit{SetWorkflow: []WorkflowField{c.set}}); got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
	// internal: false is the default and removes the field.
	src := strings.Replace(actionSource, "category: demo\n", "category: demo\ninternal: true\n", 1)
	if got := editAction(t, src, WorkflowEdit{SetWorkflow: []WorkflowField{{Field: "internal", Value: false}}}); got != actionSource {
		t.Errorf("internal false:\n%s", got)
	}
}

// The fields under with: and outputs: are the keys of a mapping: a block entry is changed
// in place, a one-line entry ({ … }) written anew with its comment.
func TestEditActionEntries(t *testing.T) {
	for _, c := range []struct {
		name string
		edit EntryEdit
		old  string
		new  string
	}{
		{"set block field", EntryEdit{List: "with", Op: "set", Index: 0, Field: "description", Value: "Who to greet"},
			"    required: true   # always given\n", "    required: true   # always given\n    description: Who to greet\n"},
		{"remove block field", EntryEdit{List: "with", Op: "set", Index: 0, Field: "required", Value: false},
			"    required: true   # always given\n", ""},
		{"default number", EntryEdit{List: "with", Op: "set", Index: 0, Field: "default", Value: 3.0},
			"    required: true   # always given\n", "    required: true   # always given\n    default: 3\n"},
		{"set flow field", EntryEdit{List: "with", Op: "set", Index: 1, Field: "default", Value: "warm"},
			"  tone: { type: string, enum: [warm, short] }   # how to greet\n",
			"  tone: { type: string, enum: [warm, short], default: warm }   # how to greet\n"},
		{"flow enum", EntryEdit{List: "with", Op: "set", Index: 1, Field: "enum", Value: []any{"warm"}},
			"  tone: { type: string, enum: [warm, short] }   # how to greet\n", "  tone: { type: string, enum: [warm] }   # how to greet\n"},
		{"connection types", EntryEdit{List: "with", Op: "set", Index: 0, Field: "connectionTypes", Value: []any{"smtp", "m365"}},
			"    required: true   # always given\n", "    required: true   # always given\n    connectionTypes: [smtp, m365]\n"},
		{"rename", EntryEdit{List: "with", Op: "set", Index: 0, Field: "name", Value: "person"},
			"  name:\n", "  person:\n"},
		{"rename flow", EntryEdit{List: "with", Op: "set", Index: 1, Field: "name", Value: "style"},
			"  tone: {", "  style: {"},
		{"add field", EntryEdit{List: "with", Op: "add", Name: "polite"},
			"  tone: { type: string, enum: [warm, short] }   # how to greet\n",
			"  tone: { type: string, enum: [warm, short] }   # how to greet\n  polite:\n    type: string\n"},
		{"delete field", EntryEdit{List: "with", Op: "delete", Index: 0},
			"  name:\n    type: string\n    required: true   # always given\n", ""},
		{"move field", EntryEdit{List: "with", Op: "move", Index: 1, By: -1},
			"  name:\n    type: string\n    required: true   # always given\n  tone: { type: string, enum: [warm, short] }   # how to greet\n",
			"  tone: { type: string, enum: [warm, short] }   # how to greet\n  name:\n    type: string\n    required: true   # always given\n"},
		{"output value", EntryEdit{List: "outputs", Op: "set", Index: 0, Field: "value", Value: "{{ with.name }}"},
			"    value: \"{{ results.say.output }}\"\n", "    value: \"{{ with.name }}\"\n"},
		{"output type", EntryEdit{List: "outputs", Op: "set", Index: 0, Field: "type", Value: "string"},
			"    value: \"{{ results.say.output }}\"\n", "    value: \"{{ results.say.output }}\"\n    type: string\n"},
		{"add output", EntryEdit{List: "outputs", Op: "add", Name: "length"},
			"    value: \"{{ results.say.output }}\"\n", "    value: \"{{ results.say.output }}\"\n  length:\n    value: \"\"\n"},
		{"delete last output", EntryEdit{List: "outputs", Op: "delete", Index: 0},
			"outputs:\n  text:\n    value: \"{{ results.say.output }}\"\n", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(actionSource, c.old) {
				t.Fatalf("test source has no %q", c.old)
			}
			want := strings.Replace(actionSource, c.old, c.new, 1)
			if got := editAction(t, actionSource, WorkflowEdit{Entries: []EntryEdit{c.edit}}); got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

// A composite action without with: or outputs: gets the mapping at its place; an empty
// one ("with: {}") is replaced; a field without any settings ("name: {}") is expanded.
func TestEditActionCreatesMapping(t *testing.T) {
	src := "apiVersion: runnel/v1\nkind: Action\nlabel: Greet\nexample: x\nactions:\n  - id: start\n    type: core.start\n"
	got := editAction(t, src, WorkflowEdit{Entries: []EntryEdit{{List: "outputs", Op: "add", Name: "id"}}})
	if !strings.Contains(got, "label: Greet\noutputs:\n  id:\n    value: \"\"\nexample: x\n") {
		t.Errorf("outputs:\n%s", got)
	}
	got = editAction(t, got, WorkflowEdit{Entries: []EntryEdit{{List: "with", Op: "add", Name: "who"}}})
	if !strings.Contains(got, "label: Greet\nwith:\n  who:\n    type: string\noutputs:") {
		t.Errorf("with:\n%s", got)
	}
	empty := strings.Replace(src, "example: x\n", "with: {}\n", 1)
	got = editAction(t, empty, WorkflowEdit{Entries: []EntryEdit{{List: "with", Op: "add", Name: "who"}}})
	if !strings.Contains(got, "label: Greet\nwith:\n  who:\n    type: string\nactions:") {
		t.Errorf("with {}:\n%s", got)
	}
	bare := strings.Replace(src, "example: x\n", "with:\n  who:\n", 1)
	got = editAction(t, bare, WorkflowEdit{Entries: []EntryEdit{{List: "with", Op: "set", Index: 0, Field: "required", Value: true}}})
	if !strings.Contains(got, "with:\n  who:\n    required: true\nactions:") {
		t.Errorf("who:\n%s", got)
	}
	got = editAction(t, got, WorkflowEdit{Entries: []EntryEdit{{List: "with", Op: "set", Index: 0, Field: "required", Value: nil}}})
	if !strings.Contains(got, "with:\n  who: {}\nactions:") {
		t.Errorf("last field:\n%s", got)
	}
	// "who: {}" stays in flow style.
	got = editAction(t, got, WorkflowEdit{Entries: []EntryEdit{{List: "with", Op: "set", Index: 0, Field: "type", Value: "integer"}}})
	if !strings.Contains(got, "with:\n  who: { type: integer }\nactions:") {
		t.Errorf("who {}:\n%s", got)
	}
}

// The content of a composite action is changed on the canvas like a workflow.
func TestEditActionCanvas(t *testing.T) {
	got := editAction(t, actionSource, WorkflowEdit{
		Add:      []NewAction{{ID: "done", Type: "core.log"}},
		AddLinks: []model.Link{{From: "say", To: "done"}},
		Move:     map[string]model.Point{"done": {X: 400, Y: 120}},
		Set:      []SetField{{ID: "say", Field: "with.message", Value: "Hi {{ with.name }}"}},
	})
	for _, want := range []string{
		"  - id: done\n    type: core.log\n",
		"  - { from: say, to: done }\n",
		"      message: Hi {{ with.name }}\n",
		"layout:\n  done: { x: 400, y: 120 }\n",
		"# Greets someone.\napiVersion: runnel/v1\nkind: Action\nlabel: Greet\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	got = editAction(t, actionSource, WorkflowEdit{Rename: map[string]string{"say": "greet"}})
	if !strings.Contains(got, "  - id: greet\n") || !strings.Contains(got, "to: greet }") {
		t.Errorf("rename:\n%s", got)
	}
}

func TestEditActionErrors(t *testing.T) {
	for _, c := range []struct {
		edit WorkflowEdit
		want string
	}{
		{WorkflowEdit{SetWorkflow: []WorkflowField{{Field: "label", Value: nil}}}, "label: the field is required"},
		{WorkflowEdit{SetWorkflow: []WorkflowField{{Field: "label", Value: " "}}}, "label: the field is required"},
		{WorkflowEdit{SetWorkflow: []WorkflowField{{Field: "internal", Value: "yes"}}}, "internal: expected true or false"},
		{WorkflowEdit{SetWorkflow: []WorkflowField{{Field: "category", Value: true}}}, "category: expected a text"},
		{WorkflowEdit{SetWorkflow: []WorkflowField{{Field: "settings.timeout", Value: "1m"}}}, `field "settings.timeout" of the composite action`},
		{WorkflowEdit{Entries: []EntryEdit{{List: "parameters", Op: "add", Name: "x"}}}, `no list "parameters"`},
		{WorkflowEdit{Entries: []EntryEdit{{List: "with", Op: "add", Name: "tone"}}}, `"tone" exists already`},
		{WorkflowEdit{Entries: []EntryEdit{{List: "with", Op: "add", Name: "a b"}}}, `invalid name "a b"`},
		{WorkflowEdit{Entries: []EntryEdit{{List: "with", Op: "set", Index: 0, Field: "name", Value: "tone"}}}, `"tone" exists already`},
		{WorkflowEdit{Entries: []EntryEdit{{List: "with", Op: "set", Index: 0, Field: "value", Value: "x"}}}, `field "value" of a field cannot be changed here`},
		{WorkflowEdit{Entries: []EntryEdit{{List: "with", Op: "set", Index: 0, Field: "connectionTypes", Value: "smtp"}}}, "connectionTypes: expected a list of texts"},
		{WorkflowEdit{Entries: []EntryEdit{{List: "outputs", Op: "set", Index: 0, Field: "required", Value: true}}}, `field "required" of a output cannot be changed here`},
		{WorkflowEdit{Entries: []EntryEdit{{List: "outputs", Op: "set", Index: 3, Field: "value", Value: "x"}}}, "output #4: it does not exist"},
	} {
		_, err := EditAction("greet.action.yaml", []byte(actionSource), c.edit)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: got %v, want %q", c.edit, err, c.want)
		}
	}
	// A mapping in flow style is not changed in the properties.
	src := strings.Replace(actionSource, "outputs:\n  text:\n    value: \"{{ results.say.output }}\"\n", "outputs: { text: { value: x } }\n", 1)
	_, err := EditAction("greet.action.yaml", []byte(src), WorkflowEdit{Entries: []EntryEdit{{List: "outputs", Op: "add", Name: "n"}}})
	if err == nil || !strings.Contains(err.Error(), "flow style") {
		t.Errorf("flow mapping: %v", err)
	}
	// A file that is not a composite action.
	_, err = EditAction("greet.action.yaml", []byte(entriesSource), WorkflowEdit{})
	if err == nil {
		t.Error("workflow as composite action: no error")
	}
}
