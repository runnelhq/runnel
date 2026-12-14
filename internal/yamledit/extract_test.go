package yamledit

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
)

const extractName = "workflows/daily-import.workflow.yaml"

func readExtractWorkflow(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/extract/daily-import.workflow.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestExtractWorkflow(t *testing.T) {
	res, err := ExtractWorkflow(extractName, readExtractWorkflow(t), Extract{IDs: []string{"list", "extract"}, Name: "unpack", Label: "Unpack Orders"})
	if err != nil {
		t.Fatal(err)
	}
	wantAction := `# Moved from workflows/daily-import.workflow.yaml
apiVersion: runnel/v1
kind: Action
label: Unpack Orders
with:
  source:
    type: string
    required: true
  day:
    type: string
    required: true
  work:
    type: string
    required: true
outputs:
  list:
    value: "{{ results.list.output }}"
actions:
  - id: start
    type: core.start
  # Unpacks only the CSV files.
  - id: extract
    type: archive.extract
    with:
      source: "{{ with.source }}"
      target: work/{{ with.day }}
      pattern: "*.csv"
  - id: list
    type: file.list
    with:
      folder: "{{ with.work }}/{{ with.day }}"
links:
  - { from: start, to: extract }
  - { from: extract, to: list }
layout:
  start: { x: 40, y: 120 }
  extract: { x: 280, y: 120 }
  list: { x: 520, y: 120 }
`
	if res.Action != wantAction {
		t.Errorf("action:\n%s\nwant:\n%s", res.Action, wantAction)
	}
	wantWorkflow := `# Downloads the orders of a day, unpacks them and imports them.
kind: Workflow
apiVersion: runnel/v1
parameters:
  - name: DAY
    type: string
    required: true
outputs:
  - name: FILES
    value: "{{ len(results.unpack.output.list) }}"
actions:
  - id: start
    type: core.start
  - id: download
    type: http.download
    with:
      url: https://shop.example/export/{{ params.DAY }}.zip
      target: in/orders.zip
  - id: import
    type: core.run-pipeline
    with:
      pipeline: import
      params: { FILES: "{{ results.unpack.output.list }}" }
  - id: report
    type: core.log
    with:
      message: "{{ len(results.unpack.output.list) }} files of {{ params.DAY }}"
  - id: unpack
    type: project.unpack
    with:
      source: "{{ results.download.output.path }}"
      day: "{{ params.DAY }}"
      work: ${WORK}
links:
  - { from: start, to: download }
  - { from: download, to: unpack }
  - { from: unpack, to: import }
  - { from: unpack, to: report, when: failure }
layout:
  start: { x: 40, y: 120 }
  download: { x: 280, y: 120 }
  import: { x: 1000, y: 40 }
  report: { x: 1000, y: 200 }
  unpack: { x: 520, y: 120 }
`
	if res.Workflow != wantWorkflow {
		t.Errorf("workflow:\n%s\nwant:\n%s", res.Workflow, wantWorkflow)
	}
	if res.References != 3 {
		t.Errorf("references = %d, want 3", res.References)
	}
	checkValues(t, res.Fields, []string{"source=results.download.output.path", "day=params.DAY:string", "work=${WORK}"})
	if f := res.Fields[1]; !slices.Equal(f.UsedBy, []Use{{"extract", "target"}, {"list", "folder"}}) {
		t.Errorf("day used by %v", f.UsedBy)
	}
	checkValues(t, res.Outputs, []string{"list=results.list.output"})
	if o := res.Outputs[0]; !slices.Equal(o.UsedBy, []Use{{"outputs", "value"}, {"import", "params"}, {"report", "message"}}) {
		t.Errorf("list used by %v", o.UsedBy)
	}
	var links []string
	for _, l := range res.Links {
		links = append(links, l.From+">"+l.To+":"+l.When+" was "+strings.Join(l.Was, ","))
	}
	if want := []string{"download>unpack: was download → extract", "unpack>import: was list → import", "unpack>report:failure was list → report"}; !slices.Equal(links, want) {
		t.Errorf("links = %q, want %q", links, want)
	}
	if c, err := model.ReadCompositeAction("unpack.action.yaml", []byte(res.Action)); c == nil || err != nil {
		t.Errorf("the new file cannot be read: %v", err)
	}
}

// checkValues compares fields or outputs as name=key[:type].
func checkValues(t *testing.T, vs []ExtractValue, want []string) {
	t.Helper()
	var got []string
	for _, v := range vs {
		s := v.Name + "=" + v.Key
		if v.Type != "" {
			s += ":" + v.Type
		}
		got = append(got, s)
	}
	if !slices.Equal(got, want) {
		t.Errorf("values = %q, want %q", got, want)
	}
}

func TestExtractNames(t *testing.T) {
	res, err := ExtractWorkflow(extractName, readExtractWorkflow(t), Extract{IDs: []string{"extract", "list"}, Name: "unpack",
		Label: "Unpack: orders", Description: "Unpacks the orders of a day", Step: "orders",
		Fields:  map[string]ValueName{"results.download.output.path": {Name: "archive"}, "${WORK}": {Type: "string"}},
		Outputs: map[string]ValueName{"results.list.output": {Name: "files", Type: "list"}}})
	if err != nil {
		t.Fatal(err)
	}
	checkValues(t, res.Fields, []string{"archive=results.download.output.path", "day=params.DAY:string", "work=${WORK}:string"})
	checkValues(t, res.Outputs, []string{"files=results.list.output:list"})
	for _, want := range []string{`label: "Unpack: orders"`, "description: Unpacks the orders of a day", "  files:\n    type: list\n",
		`source: "{{ with.archive }}"`} {
		if !strings.Contains(res.Action, want) {
			t.Errorf("action without %q:\n%s", want, res.Action)
		}
	}
	for _, want := range []string{"  - id: orders\n    type: project.unpack\n", "archive: \"{{ results.download.output.path }}\"",
		"{{ results.orders.output.files }}", "{ from: orders, to: report, when: failure }"} {
		if !strings.Contains(res.Workflow, want) {
			t.Errorf("workflow without %q:\n%s", want, res.Workflow)
		}
	}
}

const extractSmall = `kind: Workflow
apiVersion: runnel/v1
actions:
  - id: start
    type: core.start
  - id: a
    type: core.log
    with:
      message: hello
  - id: b
    type: mail.send
    join: first
    with:
      password: ${secret:SMTP}
      subject: "{{ params.SUBJECT }}"
  - id: c
    type: core.log
    with:
      message: "{{ results.b?.output ?? 'none' }} {{ results['a'].status }}"
links:
  - { from: start, to: a }
  - { from: a, to: b }
  - { from: start, to: b }
  - { from: b, to: c, when: "{{ results.b.output.sent > 0 }}" }
`

func TestExtractSecretsAndJoin(t *testing.T) {
	res, err := ExtractWorkflow("w.workflow.yaml", []byte(strings.ReplaceAll(extractSmall, "\n", "\r\n")),
		Extract{IDs: []string{"b"}, Name: "notify", Label: "Notify", Step: "notify-1"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Action, "  password:\r\n    type: string\r\n    required: true\r\n    format: secret\r\n") ||
		!strings.Contains(res.Action, "password: \"{{ with.password }}\"") {
		t.Errorf("secret field missing:\n%s", res.Action)
	}
	for _, want := range []string{"    join: first\r\n", "      password: ${secret:SMTP}\r\n", `{{ results['notify-1']?.output?.b ?? 'none' }}`,
		`{ from: notify-1, to: c, when: "{{ results[\"notify-1\"].output.sent > 0 }}" }`, "{ from: a, to: notify-1 }", "{ from: start, to: notify-1 }"} {
		if !strings.Contains(res.Workflow, want) {
			t.Errorf("workflow without %q:\n%s", want, res.Workflow)
		}
	}
	if strings.Contains(strings.ReplaceAll(res.Workflow, "\r\n", ""), "\n") {
		t.Error("the workflow lost its CRLF line ends")
	}
	checkValues(t, res.Outputs, []string{"b=results.b?.output", "sent=results.b.output.sent"})
	if res.Fields[0].Secret != true || res.Fields[1].Name != "subject" {
		t.Errorf("fields = %+v", res.Fields)
	}
}

func TestExtractRefused(t *testing.T) {
	daily := string(readExtractWorkflow(t))
	tests := []struct {
		name, text string
		ids        []string
		step       string
		want       []string
		sel        []string
	}{
		{"start", daily, []string{"start", "download"}, "", []string{"start is the start of the workflow"}, nil},
		{"gap", daily, []string{"extract", "import"}, "", []string{"list lies between the selected actions but is not selected"}, []string{"list"}},
		{"two exits", strings.Replace(daily, "  - { from: list, to: import }", "  - { from: list, to: import }\n  - { from: extract, to: report, when: failure }", 1),
			[]string{"extract", "list"}, "", []string{"links leave the selection from list and extract"}, nil},
		{"used id", daily, []string{"extract"}, "report", []string{`an action "report" already exists`}, nil},
		{"selected id", daily, []string{"extract"}, "extract", []string{`an action "extract" already exists`}, nil},
		{"loop", strings.Replace(daily, "  - { from: list, to: import }", "  - { from: list, to: import }\n  - { from: import, to: extract, loop: true }", 1),
			[]string{"extract", "list"}, "", []string{"the loop from import to extract crosses the border of the selection"}, nil},
		{"join", strings.ReplaceAll(extractSmall, "join: first", "join: each"), []string{"a", "b"}, "",
			[]string{"b waits for its links with join: each"}, nil},
		{"whole params", strings.Replace(daily, `"{{ results.download.output.path }}"`, `"{{ len(params) }}"`, 1),
			[]string{"extract"}, "", []string{"extract uses params as a whole"}, nil},
		{"variable in expression", strings.Replace(daily, `"{{ results.download.output.path }}"`, `"{{ '${WORK}' }}"`, 1),
			[]string{"extract"}, "", []string{"extract uses ${WORK} inside an expression"}, nil},
		{"shared line", strings.Replace(daily, "  - id: list\n    type: file.list\n    with:\n      folder: ${WORK}/{{ params.DAY }}\n",
			"  - { id: list, type: file.list, with: { folder: x } }\n", 1), []string{"extract"}, "", nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ExtractWorkflow(extractName, []byte(tt.text), Extract{IDs: tt.ids, Name: "unpack", Label: "Unpack", Step: tt.step})
			var r *Refusal
			if tt.want == nil {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if !errors.As(err, &r) {
				t.Fatalf("error = %v, want a refusal", err)
			}
			var got []string
			for _, x := range r.Reasons {
				got = append(got, x.Text)
				if x.Hint == "" {
					t.Errorf("reason %q without hint", x.Text)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("reasons = %q, want %q", got, tt.want)
			}
			if tt.sel != nil && !slices.Equal(r.Reasons[0].Select, tt.sel) {
				t.Errorf("select = %q, want %q", r.Reasons[0].Select, tt.sel)
			}
		})
	}
}

func TestExtractErrors(t *testing.T) {
	data := readExtractWorkflow(t)
	tests := []struct {
		x    Extract
		want string
	}{
		{Extract{Name: "x", Label: "X"}, "nothing to move"},
		{Extract{IDs: []string{"nope"}, Name: "x", Label: "X"}, `cannot move action "nope": it does not exist`},
		{Extract{IDs: []string{"list"}, Name: "Bad Name", Label: "X"}, `invalid name "Bad Name"`},
		{Extract{IDs: []string{"list"}, Name: "x"}, "needs a label"},
		{Extract{IDs: []string{"list"}, Name: "x", Label: "X", Step: "1x"}, "invalid"},
		{Extract{IDs: []string{"list"}, Name: "x", Label: "X", Fields: map[string]ValueName{"params.DAY": {Type: "list"}}}, `invalid type "list" of field`},
		{Extract{IDs: []string{"list"}, Name: "x", Label: "X", Fields: map[string]ValueName{"params.DAY": {Name: "a b"}}}, `invalid field name "a b"`},
		{Extract{IDs: []string{"extract", "list"}, Name: "x", Label: "X",
			Fields: map[string]ValueName{"params.DAY": {Name: "same"}, "${WORK}": {Name: "same"}}}, `two fields are named "same"`},
		{Extract{IDs: []string{"list"}, Name: "x", Label: "X", Outputs: map[string]ValueName{"results.list.output": {Type: "table"}}}, `invalid type "table" of output`},
	}
	for _, tt := range tests {
		_, err := ExtractWorkflow(extractName, data, tt.x)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%+v: error = %v, want %q", tt.x, err, tt.want)
		}
	}
	if _, err := ExtractWorkflow(extractName, []byte("kind: Workflow\nactions: ["), Extract{IDs: []string{"a"}, Name: "x", Label: "X"}); err == nil {
		t.Error("an unreadable workflow was accepted")
	}
}

func TestFieldName(t *testing.T) {
	for in, want := range map[string]string{"MAX_WAIT": "maxWait", "file-name": "fileName", "path": "path", "_x": "x", "9": "", "SMTP": "smtp", "aB": "aB"} {
		if got := fieldName(in); got != want {
			t.Errorf("fieldName(%q) = %q, want %q", in, got, want)
		}
	}
}

// fakeCatalog answers like the catalog of the project for the types of the example.
type fakeCatalog struct{}

func (fakeCatalog) NotAllowed(typ string) string {
	if typ == "http.download" {
		return "it is not allowed here"
	}
	return ""
}

func (fakeCatalog) OutputType(typ, path string) string {
	return map[string]string{"http.download output.path": "string", "file.list output": "list",
		"file.list output[].size": "integer"}[typ+" "+path]
}

func (fakeCatalog) FieldType(typ, field string) string {
	return map[string]string{"file.list folder": "string", "archive.extract pattern": "string"}[typ+" "+field]
}

func TestExtractTypesFromCatalog(t *testing.T) {
	res, err := ExtractWorkflow(extractName, readExtractWorkflow(t), Extract{IDs: []string{"extract", "list"}, Name: "unpack",
		Label: "Unpack", Catalog: fakeCatalog{}})
	if err != nil {
		t.Fatal(err)
	}
	types := map[string]string{}
	for _, v := range append(res.Fields, res.Outputs...) {
		types[v.Name] = v.Type
	}
	want := map[string]string{"source": "string", "day": "string", "work": "string", "list": "list"}
	for name, typ := range want {
		if types[name] != typ {
			t.Errorf("type of %s = %q, want %q (all: %v)", name, types[name], typ, types)
		}
	}
	if !strings.Contains(res.Action, "    type: list") {
		t.Errorf("the output has no type list:\n%s", res.Action)
	}
}

func TestExtractRefusedByCatalog(t *testing.T) {
	daily := readExtractWorkflow(t)
	for _, tt := range []struct {
		ids  []string
		want string
	}{
		{[]string{"import"}, "import takes {{ results.list.output }}, a list, from outside"},
		{[]string{"download"}, "download uses http.download, which a building block cannot use"},
	} {
		_, err := ExtractWorkflow(extractName, daily, Extract{IDs: tt.ids, Name: "unpack", Label: "Unpack", Catalog: fakeCatalog{}})
		r, ok := errors.AsType[*Refusal](err)
		if !ok || len(r.Reasons) != 1 || r.Reasons[0].Text != tt.want {
			t.Errorf("%v: got %v, want refusal %q", tt.ids, err, tt.want)
		}
	}
}
