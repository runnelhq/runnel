package composite

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/schema"
)

func parse(t testing.TB, name, text string) *model.CompositeAction {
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
			`field "web": action "c" does not accept connections of type http (accepted: smtp, m365)`,
			`action "a": field "none" is not a connection`,
		}},
		{"paths", `with:
  folder: {}
actions:
  - { id: start, type: core.start }
  - { id: ok, type: file.copy, with: { source: "in/*.csv", target: "{{ with.folder }}" } }
  - { id: abs, type: file.read, with: { path: "C:\\temp\\a.txt" } }
  - { id: up, type: archive.create, with: { source: "out/../../x", target: "a.zip" } }
  - { id: mail, type: mail.send, with: { to: x, subject: y, attachments: [out/a.pdf, /etc/passwd] } }
  - { id: const, type: file.delete, with: { path: "{{ 'C:/temp' }}/x" } }
  - { id: list, type: file.read, with: { path: "{{ results.ok.output.files[0] }}" } }
  - { id: msg, type: core.log, with: { message: "C:\\temp" } }
`, []string{
			`action "abs": field "path": fixed path "C:\\temp\\a.txt" leaves the project folder; pass it as a field under with:`,
			`action "up": field "source": fixed path "out/../../x" leaves the project folder`,
			`action "mail": field "attachments": fixed path "/etc/passwd" leaves the project folder`,
			`action "const": field "path": path "{{ 'C:/temp' }}/x" starts with an expression that uses no value of with: or of an inner step`,
		}},
		{"literal", `with:
  value: {}
actions:
  - { id: start, type: core.start }
  - { id: sql, type: db.query, with: { connection: shop, sql: "SELECT '{{ with.value }}'" } }
  - { id: ok, type: db.execute, with: { connection: shop, sql: "DELETE FROM t WHERE a = @a", params: { a: "{{ with.value }}" } } }
  - { id: run, type: shell.run, with: { program: "{{ with.value }}", args: ["{{ with.value }}"] } }
  - { id: ps, type: shell.powershell, with: { script: "echo {{ with.value }}" } }
  - { id: js, type: core.script, with: { script: "return '{{ x }}'" } }
  - { id: file, type: core.script, with: { file: "scripts/{{ with.value }}.js" } }
`, []string{
			`:8:63: the statement must not contain ${…} or {{ … }}: write @name and give the value under params`,
			`:10:50: the program must not contain {{ … }}: pass values as args`,
			`:11:55: the script must not contain ${…} or {{ … }}`,
			`action "file": field "file": the code file of a composite action of a plugin must be fixed`,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := parse(t, tt.name+".action.yaml", "label: T\n"+tt.text)
			errs := check(c, reg, Origin{Namespace: model.ProjectNamespace, Source: InPlugin})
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

func TestPathProblem(t *testing.T) {
	leaves := []string{
		"/etc", `\data`, `\\server\share\x`, `C:\temp`, "c:temp", "D:/x", "..", "../x", "a/../..", `a\..\..\b`,
		"./../x", "{{ with.a }}/../..", "out/{{ with.name }}/../../..", "{{ 'C:/x' }}", "{{ run.id }}/x",
	}
	for _, p := range leaves {
		if pathProblem(p) == "" {
			t.Errorf("pathProblem(%q) = \"\", want a problem", p)
		}
	}
	inside := []string{
		"", "a.txt", "out/*.csv", `out\a.csv`, "a/../b", "./a", "a/./b/..", "{{ with.folder }}", "{{ with.dir }}/../x",
		"out/{{ with.name }}.csv", "{{ results.list.output.files[0] }}", "..a/b", "C", "{{ with.a + }}",
	}
	for _, p := range inside {
		if problem := pathProblem(p); problem != "" {
			t.Errorf("pathProblem(%q) = %q, want none", p, problem)
		}
	}
}

// TestPathFields checks that the fields of built-in actions that name local files or
// folders are marked as paths (schema option path), so that composite actions keep fixed
// paths in the project folder; fields on a server (transfer.*) are not.
func TestPathFields(t *testing.T) {
	want := map[string]bool{
		"archive.create.source": true, "archive.create.target": true, "archive.extract.source": true,
		"archive.extract.target": true, "core.script.file": true, "file.copy.source": true, "file.copy.target": true,
		"file.delete.path": true, "file.exists.path": true, "file.list.folder": true, "file.mkdir.path": true,
		"file.move.source": true, "file.move.target": true, "file.read.path": true, "file.wait.path": true,
		"file.write.path": true, "http.request.saveTo": true, "mail.save-attachments.target": true, "mail.send.attachments": true,
		"shell.powershell.file": true, "shell.powershell.workdir": true, "shell.run.workdir": true,
		"system.disk.path": true, "transfer.download.target": true, "transfer.upload.source": true,
	}
	reg := actions.Builtin()
	got := map[string]bool{}
	for _, d := range reg.Descriptors() {
		if d.Schema == nil {
			continue
		}
		for _, p := range d.Schema.Properties {
			key := d.Type + "." + p.Name
			if p.Schema.Format == schema.FormatProgram {
				// A program, not data: through PATH or absolute, e.g. C:\Program Files\…
				// (ADR 0023); it takes no expressions, so a caller cannot choose it.
				continue
			}
			if p.Schema.Path {
				got[key] = true
			} else if strings.Contains(p.Schema.Description, "relative to the project folder") {
				t.Errorf("%s names a file relative to the project folder but is not marked as a path", key)
			}
		}
	}
	for key := range want {
		if !got[key] {
			t.Errorf("%s is not marked as a path", key)
		}
	}
	for key := range got {
		if !want[key] {
			t.Errorf("%s is marked as a path; add it to the test if that is right", key)
		}
	}
}
