package composite

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/schema"
)

func parse(t *testing.T, name, text string) *model.CompositeAction {
	t.Helper()
	c, err := model.ParseCompositeAction(name, []byte("apiVersion: runnel/v1\nkind: Action\n"+text))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDescriptor(t *testing.T) {
	c := parse(t, "send.action.yaml", `label: Send
description: Sends a file
category: network
with:
  file: { required: true, description: File to send, example: out/a.csv }
  tries: { type: integer, default: 3, enum: [1, 3] }
  mail: { format: connection, connectionTypes: [smtp] }
  key: { format: secret }
  note: { format: text }
outputs:
  id: { type: string, description: Id of the mail, value: "{{ results.send.output.id }}" }
  all: { value: "{{ results }}" }
errors: Fails when the mail cannot be sent.
limits: [At most 10 MB.]
example: |
  type: project.send
  with: { file: out/a.csv }
actions:
  - { id: start, type: core.start }
`)
	d := Descriptor(c, Type(model.ProjectNamespace, c))
	if d.Type != "project.send" || d.Kind != "action" || d.Category != "network" || d.Label != "Send" || d.Description != "Sends a file" {
		t.Errorf("descriptor = %+v", d)
	}
	if d.Errors != "Fails when the mail cannot be sent." || len(d.Limits) != 1 || !strings.HasPrefix(d.Example, "type: project.send") {
		t.Errorf("reference = %+v, example %q", d.Reference, d.Example)
	}
	if len(d.Outputs) != 2 || d.Outputs[0].Name != "output.id" || d.Outputs[0].Type != "string" || d.Outputs[1].Type != "any" {
		t.Errorf("outputs = %+v", d.Outputs)
	}
	got, err := json.Marshal(d.Schema)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","properties":{` +
		`"file":{"type":"string","description":"File to send","examples":["out/a.csv"]},` +
		`"tries":{"type":"integer","enum":[1,3],"default":3},` +
		`"mail":{"type":"string","format":"runnel-connection","x-runnel-connection":["smtp"]},` +
		`"key":{"type":"string","format":"runnel-secret"},` +
		`"note":{"type":"string","format":"runnel-text"}},` +
		`"required":["file"],"additionalProperties":false}`
	if string(got) != want {
		t.Errorf("schema =\n%s\nwant\n%s", got, want)
	}
	if err := schema.CheckConfig(d.Schema, map[string]any{"tries": 1}); err == nil || !strings.Contains(err.Error(), `missing required field "file"`) {
		t.Errorf("CheckConfig without file = %v", err)
	}
	if err := schema.CheckConfig(d.Schema, map[string]any{"file": "a", "other": 1}); err == nil || !strings.Contains(err.Error(), `unknown field "other"`) {
		t.Errorf("CheckConfig with an unknown field = %v", err)
	}
}

func TestDescriptorUnknownCategory(t *testing.T) {
	c := parse(t, "x.action.yaml", "label: X\ncategory: other\nactions:\n  - { id: start, type: core.start }\n")
	if errs := c.Validate(); len(errs) != 1 || !strings.Contains(errs[0].Error(), `warning: unknown category "other"`) {
		t.Errorf("Validate = %v", errs)
	}
	if d := Descriptor(c, "project.x"); d.Category != "" {
		t.Errorf("category = %q, want none for an unknown one", d.Category)
	}
}

func TestCheck(t *testing.T) {
	reg := actions.Builtin()
	tests := []struct {
		name, text string
		want       []string // parts of the messages, in order; none: no problems
	}{
		{"fine", `with:
  mail: { format: connection, connectionTypes: [smtp] }
  key: { format: secret }
  to: { required: true }
actions:
  - { id: start, type: core.start }
  - id: send
    type: mail.send
    with: { connection: "{{ with.mail }}", to: "{{ with.to }}", subject: Hello }
  - id: run
    type: shell.run
    with: { program: tool.exe, env: { TOKEN: "{{ with.key }}", FIXED: abc } }
links:
  - { from: start, to: send }
  - { from: send, to: run, when: "{{ with.to != '' }}" }
`, nil},
		{"response", `actions:
  - { id: start, type: core.start }
  - { id: answer, type: http.response, with: { status: 200 } }
`, []string{`action "answer": type http.response is not allowed in a composite action`}},
		{"secret-outside", `with:
  key: { format: secret }
outputs:
  leak: { value: "{{ with.key }}" }
actions:
  - { id: start, type: core.start }
  - { id: log, type: core.log, with: { message: "key {{ with['key'] }}" } }
  - { id: each, type: core.log, forEach: "{{ [with.key] }}", with: { message: "{{ row }}" } }
  - { id: all, type: core.log, with: { message: "{{ toJSON(with) }}" } }
links:
  - { from: start, to: log, when: "{{ with.key != '' }}" }
`, []string{
			`output "leak": field "key" is a secret`,
			`action "log": field "key" is a secret; it may only go into a field for secrets, as {{ with.key }}`,
			`action "each" forEach: field "key" is a secret`,
			`action "all": with as a whole holds fields of format secret`,
			`link #1: field "key" is a secret`,
		}},
		{"secret-field", `with:
  plain: {}
  key: { format: secret }
actions:
  - { id: start, type: core.start }
  - { id: a, type: shell.run, with: { program: x, env: { A: "{{ with.plain }}" } } }
  - { id: b, type: shell.run, with: { program: x, env: { B: "Bearer {{ with.key }}" } } }
`, []string{
			`action "a": field "plain" is not a secret; give it format: secret`,
			`action "b": a field for a secret takes a field of format secret as it is`,
		}},
		{"connections", `with:
  none: {}
  any: { format: connection }
  web: { format: connection, connectionTypes: [smtp, http] }
actions:
  - { id: start, type: core.start }
  - { id: a, type: mail.send, with: { connection: "{{ with.none }}", to: x, subject: y } }
  - { id: b, type: mail.send, with: { connection: "{{ with.any }}", to: x, subject: y } }
  - { id: c, type: mail.send, with: { connection: "{{ with.web }}", to: x, subject: y } }
  - { id: d, type: mail.send, with: { connection: office, to: x, subject: y } }
`, []string{
			`field "any": connectionTypes are missing; action "b" accepts smtp`,
			`field "web": action "c" does not accept connections of type http (accepted: smtp)`,
			`action "a": field "none" is not a connection`,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := parse(t, tt.name+".action.yaml", "label: T\n"+tt.text)
			errs := Check(c, reg)
			if len(errs) != len(tt.want) {
				t.Fatalf("problems:\n%v\nwant %d", errs, len(tt.want))
			}
			errs.Sort()
			for i, w := range tt.want {
				if !strings.Contains(errs[i].Error(), w) {
					t.Errorf("problem %d = %v, want %q", i, errs[i], w)
				}
			}
		})
	}
}

func TestCircles(t *testing.T) {
	types := map[string]*model.CompositeAction{}
	add := func(name string, calls ...string) {
		text := "label: X\nactions:\n  - { id: start, type: core.start }\n"
		for i, c := range calls {
			text += "  - { id: s" + string(rune('a'+i)) + ", type: " + c + " }\n"
		}
		c := parse(t, name+".action.yaml", text)
		types[Type(model.ProjectNamespace, c)] = c
	}
	add("a", "project.b")
	add("b", "core.log", "project.c")
	add("c", "project.b")
	add("d", "project.d")
	add("e", "project.a")
	errs := Circles(types)
	errs.Sort()
	want := []string{
		"b.action.yaml:7:21: project.b calls itself: project.b → project.c → project.b",
		"d.action.yaml:6:21: project.d calls itself: project.d → project.d",
	}
	if len(errs) != len(want) {
		t.Fatalf("circles:\n%v", errs)
	}
	for i, w := range want {
		if errs[i].Error() != w {
			t.Errorf("circle %d = %q, want %q", i, errs[i].Error(), w)
		}
	}
}
