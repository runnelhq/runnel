package yamledit

import (
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
)

const pipelineSource = `# Customers – comments must survive edits.
kind: Pipeline
apiVersion: runnel/v1
name: customers
transforms:
  - id: read
    type: csv.input
    with:
      path: in.csv   # input
  - id: types
    type: core.convert
  - { id: write, type: csv.output, with: { path: out.csv } }
links:
  - { from: read, to: types }
  - { from: types, to: write }
`

func editPipeline(t *testing.T, src string, e PipelineEdit) string {
	t.Helper()
	out, err := EditPipeline("x.pipeline.yaml", []byte(src), e)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := model.ParsePipeline("x.pipeline.yaml", out); err != nil {
		t.Fatalf("result does not parse: %v\n%s", err, out)
	}
	return string(out)
}

func TestEditPipelineAddMoveAndLinks(t *testing.T) {
	got := editPipeline(t, pipelineSource, PipelineEdit{
		Add:      []NewAction{{ID: "rejected", Type: "csv.output"}},
		Move:     map[string]model.Point{"rejected": {X: 256, Y: 380}, "read": {X: 16, Y: 130}},
		AddLinks: []model.PipelineLink{{From: "types", To: "rejected", Type: model.ErrorLink}},
	})
	want := strings.Replace(pipelineSource, "  - { id: write, type: csv.output, with: { path: out.csv } }\n",
		"  - { id: write, type: csv.output, with: { path: out.csv } }\n  - id: rejected\n    type: csv.output\n", 1)
	want += "  - { from: types, to: rejected, type: error }\nlayout:\n  read: { x: 16, y: 130 }\n  rejected: { x: 256, y: 380 }\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEditPipelineLinkType(t *testing.T) {
	got := editPipeline(t, pipelineSource, PipelineEdit{UpdateLinks: []PipelineLinkUpdate{{Index: 1, Type: new(model.ErrorLink)}}})
	if !strings.Contains(got, "  - { from: types, to: write, type: error }\n") {
		t.Errorf("to error:\n%s", got)
	}
	// data is the default and removes the field.
	got = editPipeline(t, got, PipelineEdit{UpdateLinks: []PipelineLinkUpdate{{Index: 1, Type: new(model.DataLink)}}})
	if got != pipelineSource {
		t.Errorf("back to data:\n%s", got)
	}
}

func TestEditPipelineSetAndRename(t *testing.T) {
	got := editPipeline(t, pipelineSource, PipelineEdit{Set: []SetField{
		{ID: "types", Field: "copies", Value: 2}, {ID: "read", Field: "with.delimiter", Value: ";"}}})
	for _, want := range []string{"    type: core.convert\n    copies: 2\n", "      path: in.csv   # input\n      delimiter: ;\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	got = editPipeline(t, pipelineSource, PipelineEdit{SetPipeline: []WorkflowField{{Field: "settings.strict", Value: true}}})
	if !strings.Contains(got, "name: customers\nsettings:\n  strict: true\ntransforms:\n") {
		t.Errorf("settings:\n%s", got)
	}
	got = editPipeline(t, got, PipelineEdit{SetPipeline: []WorkflowField{{Field: "settings.onError", Value: "workflows/on-error.workflow.yaml"}}})
	if !strings.Contains(got, "settings:\n  strict: true\n  onError: workflows/on-error.workflow.yaml\ntransforms:\n") {
		t.Errorf("settings.onError:\n%s", got)
	}
	got = editPipeline(t, pipelineSource, PipelineEdit{Rename: map[string]string{"types": "convert"}})
	want := strings.NewReplacer("  - id: types\n", "  - id: convert\n", "{ from: read, to: types }", "{ from: read, to: convert }",
		"{ from: types, to: write }", "{ from: convert, to: write }").Replace(pipelineSource)
	if got != want {
		t.Errorf("rename:\n%s", got)
	}
}

// TestEditPipelineMaxErrors checks maxErrors of a transform and settings.maxErrors (S17e):
// set as a number or ${…}, changed in place, removed with its line; comments stay.
func TestEditPipelineMaxErrors(t *testing.T) {
	got := editPipeline(t, pipelineSource, PipelineEdit{Set: []SetField{{ID: "read", Field: "maxErrors", Value: 10}}})
	if !strings.Contains(got, "      path: in.csv   # input\n    maxErrors: 10\n  - id: types\n") {
		t.Errorf("set:\n%s", got)
	}
	got = editPipeline(t, got, PipelineEdit{Set: []SetField{{ID: "read", Field: "maxErrors", Value: "${MAX}"}}})
	if !strings.Contains(got, "    maxErrors: ${MAX}\n") || strings.Contains(got, "maxErrors: 10") {
		t.Errorf("change:\n%s", got)
	}
	p, err := model.ParsePipeline("x.pipeline.yaml", []byte(got))
	if err != nil || p.Transforms[0].MaxErrors != "${MAX}" {
		t.Fatalf("parsed %v, %v", p, err)
	}
	if got = editPipeline(t, got, PipelineEdit{Set: []SetField{{ID: "read", Field: "maxErrors", Value: nil}}}); got != pipelineSource {
		t.Errorf("remove:\n%s", got)
	}

	got = editPipeline(t, pipelineSource, PipelineEdit{SetPipeline: []WorkflowField{{Field: "settings.maxErrors", Value: 0}}})
	if !strings.Contains(got, "name: customers\nsettings:\n  maxErrors: 0\ntransforms:\n") {
		t.Errorf("settings.maxErrors:\n%s", got)
	}
	got = editPipeline(t, got, PipelineEdit{SetPipeline: []WorkflowField{{Field: "settings.maxErrors", Value: 25}}})
	if !strings.Contains(got, "settings:\n  maxErrors: 25\ntransforms:\n") {
		t.Errorf("settings.maxErrors changed:\n%s", got)
	}
	if got = editPipeline(t, got, PipelineEdit{SetPipeline: []WorkflowField{{Field: "settings.maxErrors", Value: nil}}}); got != pipelineSource {
		t.Errorf("settings.maxErrors removed:\n%s", got)
	}
}

func TestEditPipelineDelete(t *testing.T) {
	got := editPipeline(t, pipelineSource, PipelineEdit{Delete: []string{"types"}})
	want := strings.NewReplacer("  - id: types\n    type: core.convert\n", "", "  - { from: read, to: types }\n", "",
		"  - { from: types, to: write }\n", "").Replace(pipelineSource)
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEditPipelineErrors(t *testing.T) {
	for _, tt := range []struct {
		edit PipelineEdit
		want string
	}{
		{PipelineEdit{Delete: []string{"nope"}}, `cannot delete transform "nope"`},
		{PipelineEdit{Add: []NewAction{{ID: "read", Type: "csv.input"}}}, `cannot add transform "read": the id is already used`},
		{PipelineEdit{AddLinks: []model.PipelineLink{{From: "read", To: "write", Type: "lookup"}}}, `link type "lookup" is not supported here`},
		{PipelineEdit{UpdateLinks: []PipelineLinkUpdate{{Index: 5, Type: new(model.ErrorLink)}}}, "cannot change link #6"},
		{PipelineEdit{Set: []SetField{{ID: "read", Field: "timeout", Value: "1s"}}}, `field "timeout" cannot be changed here`},
		{PipelineEdit{Set: []SetField{{ID: "write", Field: "copies", Value: 2}}}, "flow style"},
		{PipelineEdit{SetPipeline: []WorkflowField{{Field: "settings.timeout", Value: "1h"}}}, `field "settings.timeout" of the pipeline cannot be changed here`},
		{PipelineEdit{Set: []SetField{{ID: "read", Field: "maxErrors.x", Value: 1}}}, `field "maxErrors.x" cannot be changed here`},
		{PipelineEdit{Set: []SetField{{ID: "read", Field: "settings.maxErrors", Value: 1}}}, `field "settings.maxErrors" cannot be changed here`},
		{PipelineEdit{Set: []SetField{{ID: "write", Field: "maxErrors", Value: 1}}}, "flow style"},
		{PipelineEdit{SetPipeline: []WorkflowField{{Field: "maxErrors", Value: 1}}}, `field "maxErrors" of the pipeline cannot be changed here`},
		{PipelineEdit{SetPipeline: []WorkflowField{{Field: "settings.maxErrors.x", Value: 1}}}, `field "settings.maxErrors.x" of the pipeline cannot be changed here`},
	} {
		if _, err := EditPipeline("x.pipeline.yaml", []byte(pipelineSource), tt.edit); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%+v: error %v, want containing %q", tt.edit, err, tt.want)
		}
	}
}

func TestPipelineLayout(t *testing.T) {
	p, err := model.ParsePipeline("x.pipeline.yaml", []byte(pipelineSource+"layout:\n  read: { x: 16, y: 130 }\n  gone: { x: 0, y: 0 }\n"))
	if err != nil {
		t.Fatal(err)
	}
	if p.Layout["read"] != (model.Point{X: 16, Y: 130}) {
		t.Errorf("layout %v", p.Layout)
	}
	if d := p.Validate(); len(d) != 1 || !strings.Contains(d[0].Error(), `layout entry for unknown transform "gone"`) {
		t.Errorf("diags %v", d)
	}
}

// TestEditPipelineSetList checks writing "fields:" from "Detect fields" (S46): one
// mapping per line, texts with , quoted, an existing list replaced, an empty one removed.
func TestEditPipelineSetList(t *testing.T) {
	fields := [][]KeyValue{
		{{Key: "name", Value: "kdnr"}, {Key: "type", Value: "int"}},
		{{Key: "name", Value: "Weber, Anna"}},
		{{Key: "name", Value: "umsatz"}, {Key: "type", Value: "decimal"}, {Key: "format", Value: "#.##0,00"}},
	}
	got := editPipeline(t, pipelineSource, PipelineEdit{Set: []SetField{{ID: "read", Field: "with.fields", List: fields}}})
	want := strings.Replace(pipelineSource, "      path: in.csv   # input\n", `      path: in.csv   # input
      fields:
        - { name: kdnr, type: int }
        - { name: "Weber, Anna" }
        - { name: umsatz, type: decimal, format: "#.##0,00" }
`, 1)
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	again := editPipeline(t, got, PipelineEdit{Set: []SetField{{ID: "read", Field: "with.fields", List: fields[:1]}}})
	if !strings.Contains(again, "      fields:\n        - { name: kdnr, type: int }\n  - id: types") || strings.Count(again, "- { name") != 1 {
		t.Errorf("replaced:\n%s", again)
	}
	if removed := editPipeline(t, got, PipelineEdit{Set: []SetField{{ID: "read", Field: "with.fields"}}}); removed != pipelineSource {
		t.Errorf("removed:\n%s", removed)
	}
	if _, err := EditPipeline("x.pipeline.yaml", []byte(pipelineSource), PipelineEdit{Set: []SetField{{ID: "read", Field: "with.fields",
		List: [][]KeyValue{{{Key: "name", Value: "a"}, {Key: "name", Value: "b"}}}}}}); err == nil {
		t.Error("duplicate key: no error")
	}
}

// TestEditPipelineTypedListAndTexts: entries of a list may hold numbers and true/false,
// lists of texts are written in flow style (E14); other values are refused.
func TestEditPipelineTypedListAndTexts(t *testing.T) {
	got := editPipeline(t, pipelineSource, PipelineEdit{Set: []SetField{
		{ID: "read", Field: "with.fields", List: [][]KeyValue{
			{{Key: "name", Value: "total"}, {Key: "descending", Value: true}},
			{{Key: "name", Value: "amount"}, {Key: "value", Value: 9.95}, {Key: "when", Value: "{{ record.a > 0 }}"}},
		}},
	}})
	got = editPipeline(t, got, PipelineEdit{Set: []SetField{{ID: "read", Field: "with.groupBy", Texts: []string{"Datum", "Weber, Anna"}}}})
	for _, want := range []string{
		"        - { name: total, descending: true }\n",
		"        - { name: amount, value: 9.95, when: \"{{ record.a > 0 }}\" }\n",
		"      groupBy: [Datum, \"Weber, Anna\"]\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	for _, bad := range []SetField{
		{ID: "read", Field: "with.fields", List: [][]KeyValue{{{Key: "name", Value: []any{"x"}}}}},
		{ID: "read", Field: "with.params", Map: []KeyValue{{Key: "A", Value: 5.0}}},
		{ID: "read", Field: "description", Texts: []string{"a"}},
	} {
		if _, err := EditPipeline("x.pipeline.yaml", []byte(pipelineSource), PipelineEdit{Set: []SetField{bad}}); err == nil {
			t.Errorf("%+v: no error", bad)
		}
	}
}

// Renaming a transform also changes the fields that name it (format runnel-target):
// "to" in the cases and else of core.switch, else of core.filter; other values that
// happen to be the same text stay.
func TestEditPipelineRenameTargets(t *testing.T) {
	src := `kind: Pipeline
apiVersion: runnel/v1
name: route
transforms:
  - id: route
    type: core.switch
    with:
      cases:
        - { when: "{{ record.small }}", to: small }
        - when: "{{ record.big }}"
          to: "small"
      else: small
  - { id: check, type: core.filter, with: { condition: "{{ true }}", else: small } }
  - { id: note, type: core.log, with: { message: small } }
  - { id: small, type: core.dummy }
links:
  - { from: route, to: small }
  - { from: check, to: small }
`
	targets := func(typ string) [][]string {
		switch typ {
		case "core.switch":
			return [][]string{{"cases", "*", "to"}, {"else"}}
		case "core.filter":
			return [][]string{{"else"}}
		}
		return nil
	}
	got := editPipeline(t, src, PipelineEdit{Rename: map[string]string{"small": "tiny"}, Targets: targets})
	want := strings.NewReplacer(
		`to: small }`, `to: tiny }`,
		`to: "small"`, `to: tiny`, // like ids, without quotes
		"else: small\n", "else: tiny\n",
		`else: small }`, `else: tiny }`,
		`id: small,`, `id: tiny,`,
	).Replace(src)
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	// Without the targets (e.g. a workflow) only id, links and layout change.
	if got := editPipeline(t, src, PipelineEdit{Rename: map[string]string{"small": "tiny"}}); !strings.Contains(got, "      else: small\n") {
		t.Errorf("without targets:\n%s", got)
	}
}
