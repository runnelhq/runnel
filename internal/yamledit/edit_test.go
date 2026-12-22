package yamledit

import (
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
)

const editSource = `# Nightly import – comments must survive edits.
kind: Workflow
apiVersion: runnel/v1
actions:
  # the entry point
  - id: start
    type: core.start
  - id: wait
    type: core.wait
    with:
      duration: 1s   # short
  - id: report
    type: core.log
    with:
      message: |
        line one
        line two
  - { id: done, type: core.success }
links:
  - { from: start, to: wait }
  - from: wait
    to: report
  - { from: report, to: done }   # end
layout:
  start:  { x: 40,  y: 120 }
  wait:   { x: 280, y: 120 }
  report:
    x: 520
    y: 120
`

func TestEditWorkflowMove(t *testing.T) {
	got := edit(t, editSource, WorkflowEdit{Move: map[string]model.Point{"wait": {X: 288, Y: 160}, "report": {X: 600, Y: 96}, "done": {X: 840, Y: 120}}})
	want := strings.Replace(editSource, "  wait:   { x: 280, y: 120 }\n", "  wait: { x: 288, y: 160 }\n", 1)
	want = strings.Replace(want, "  report:\n    x: 520\n    y: 120\n", "  report: { x: 600, y: 96 }\n  done: { x: 840, y: 120 }\n", 1)
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEditWorkflowDelete(t *testing.T) {
	got := edit(t, editSource, WorkflowEdit{Delete: []string{"report"}})
	want := strings.Replace(editSource, "  - id: report\n    type: core.log\n    with:\n      message: |\n        line one\n        line two\n", "", 1)
	want = strings.Replace(want, "  - from: wait\n    to: report\n", "", 1)
	want = strings.Replace(want, "  - { from: report, to: done }   # end\n", "", 1)
	want = strings.Replace(want, "  report:\n    x: 520\n    y: 120\n", "", 1)
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if _, err := model.ParseWorkflow("x", []byte(got)); err != nil {
		t.Errorf("result does not parse: %v", err)
	}
}

func TestEditWorkflowKeepsComments(t *testing.T) {
	got := edit(t, editSource, WorkflowEdit{Delete: []string{"start"}})
	for _, c := range []string{"# Nightly import", "  # the entry point\n  - id: wait", "# short", "layout:\n  wait:"} {
		if !strings.Contains(got, c) {
			t.Errorf("missing %q in:\n%s", c, got)
		}
	}
}

func TestEditWorkflowCreatesLayout(t *testing.T) {
	src := "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n  - { id: log, type: core.log, with: { message: hi } }\nlinks:\n  - { from: start, to: log }"
	got := edit(t, src, WorkflowEdit{Move: map[string]model.Point{"log": {X: 280, Y: 40}, "start": {X: 40, Y: 40}}})
	want := src + "\nlayout:\n  start: { x: 40, y: 40 }\n  log: { x: 280, y: 40 }\n"
	if got != want {
		t.Errorf("got:\n%q\nwant:\n%q", got, want)
	}

	got = edit(t, src+"\nlayout: {}\n", WorkflowEdit{Move: map[string]model.Point{"start": {X: 0.5, Y: 8}}})
	if !strings.HasSuffix(got, "\nlayout:\n  start: { x: 0.5, y: 8 }\n") {
		t.Errorf("empty layout: got:\n%s", got)
	}
}

func TestEditWorkflowCRLF(t *testing.T) {
	src := strings.ReplaceAll(editSource, "\n", "\r\n")
	got := edit(t, src, WorkflowEdit{Move: map[string]model.Point{"start": {X: 0, Y: 0}}, Delete: []string{"done"}})
	if strings.Count(got, "\r\n") != strings.Count(got, "\n") {
		t.Errorf("line endings were mixed:\n%q", got)
	}
	if !strings.Contains(got, "  start: { x: 0, y: 0 }\r\n") || strings.Contains(got, "done") {
		t.Errorf("got:\n%q", got)
	}
}

func TestEditWorkflowErrors(t *testing.T) {
	for _, tt := range []struct {
		src  string
		edit WorkflowEdit
		want string
	}{
		{editSource, WorkflowEdit{Delete: []string{"nope"}}, `cannot delete action "nope"`},
		{editSource, WorkflowEdit{Move: map[string]model.Point{"nope": {}}}, `cannot move action "nope"`},
		{"kind: Workflow\nactions: [\n", WorkflowEdit{}, "syntax error"},
		{editSource, WorkflowEdit{Add: []NewAction{{ID: "wait", Type: "core.log"}}}, `cannot add action "wait": the id is already used`},
		{editSource, WorkflowEdit{Add: []NewAction{{ID: "1x", Type: "core.log"}}}, `invalid action id "1x"`},
		{editSource, WorkflowEdit{Add: []NewAction{{ID: "x", Type: "Log"}}}, `invalid action type "Log"`},
		{editSource, WorkflowEdit{Rename: map[string]string{"wait": "report"}}, `the id is already used`},
		{editSource, WorkflowEdit{Rename: map[string]string{"nope": "x"}}, `cannot rename action "nope"`},
		{editSource, WorkflowEdit{Rename: map[string]string{"wait": "x"}, Delete: []string{"done"}}, "cannot be combined"},
		{editSource, WorkflowEdit{AddLinks: []model.Link{{From: "wait", To: "nope"}}}, `action "nope" does not exist`},
		{editSource, WorkflowEdit{AddLinks: []model.Link{{From: "wait", To: "done", When: "sometimes"}}}, "not supported here"},
		{editSource, WorkflowEdit{UpdateLinks: []LinkUpdate{{Index: 0, When: new("{{ a }}\nwhen: x")}}}, "not supported here"},
		{editSource, WorkflowEdit{DeleteLinks: []int{9}}, "cannot delete link #10"},
		{editSource, WorkflowEdit{UpdateLinks: []LinkUpdate{{Index: 0, When: new("maybe")}}}, "not supported here"},
		{strings.Replace(editSource, "actions:\n", "links2: x\nactions:\n", 1), WorkflowEdit{}, "unknown field"},
		{"kind: Workflow\napiVersion: runnel/v1\nactions: [{ id: a, type: core.start }]\n", WorkflowEdit{Add: []NewAction{{ID: "b", Type: "core.log"}}}, "flow style"},
		{editSource, WorkflowEdit{Set: []SetField{{ID: "nope", Field: "timeout", Value: "1s"}}}, `cannot change action "nope": it does not exist`},
		{editSource, WorkflowEdit{Set: []SetField{{ID: "wait", Field: "type", Value: "core.log"}}}, `field "type" cannot be changed here`},
		{editSource, WorkflowEdit{Set: []SetField{{ID: "wait", Field: "with.a b", Value: "x"}}}, `cannot be changed here`},
		{editSource, WorkflowEdit{Set: []SetField{{ID: "wait", Field: "with.a", Value: []any{1}}}}, "only a text, a number or true/false"},
		{editSource, WorkflowEdit{Set: []SetField{{ID: "wait", Field: "timeout", Value: "1s"}, {ID: "wait", Field: "join", Value: "first"}}}, "only one field per action"},
		{editSource, WorkflowEdit{Set: []SetField{{ID: "done", Field: "timeout", Value: "1s"}}}, "flow style"},
		{editSource, WorkflowEdit{Set: []SetField{{ID: "wait", Field: "with.duration", Value: "1s"}}, Rename: map[string]string{"wait": "w"}}, "cannot be combined"},
	} {
		if _, err := EditWorkflow("x.workflow.yaml", []byte(tt.src), tt.edit); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("error %v, want containing %q", err, tt.want)
		}
	}
}

func TestEditWorkflowAdd(t *testing.T) {
	got := edit(t, editSource, WorkflowEdit{
		Add:      []NewAction{{ID: "log-1", Type: "core.log"}},
		Move:     map[string]model.Point{"log-1": {X: 760, Y: 120}},
		AddLinks: []model.Link{{From: "report", To: "log-1"}, {From: "wait", To: "log-1", When: "failure"}},
	})
	want := strings.Replace(editSource, "  - { id: done, type: core.success }\n",
		"  - { id: done, type: core.success }\n  - id: log-1\n    type: core.log\n", 1)
	want = strings.Replace(want, "  - { from: report, to: done }   # end\n",
		"  - { from: report, to: done }   # end\n  - { from: report, to: log-1 }\n  - { from: wait, to: log-1, when: failure }\n", 1)
	want += "  log-1: { x: 760, y: 120 }\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEditWorkflowAddCreatesLists(t *testing.T) {
	head := "kind: Workflow\napiVersion: runnel/v1\n"
	for _, tt := range []struct{ src, want string }{
		{head, head + "actions:\n  - id: start\n    type: core.start\n  - id: log\n    type: core.log\nlinks:\n  - { from: start, to: log }\n"},
		{head + "actions: []\nlinks: []\n", head + "actions:\n  - id: start\n    type: core.start\n  - id: log\n    type: core.log\nlinks:\n  - { from: start, to: log }\n"},
		// Without a list of links, it is created before the layout.
		{head + "actions:\n- id: start\n  type: core.start\nlayout:\n  start: { x: 0, y: 0 }\n",
			head + "actions:\n- id: start\n  type: core.start\n- id: log\n  type: core.log\nlinks:\n  - { from: start, to: log }\nlayout:\n  start: { x: 0, y: 0 }\n"},
	} {
		e := WorkflowEdit{Add: []NewAction{{ID: "start", Type: "core.start"}, {ID: "log", Type: "core.log"}}, AddLinks: []model.Link{{From: "start", To: "log"}}}
		if strings.Contains(tt.src, "id: start") {
			e.Add = e.Add[1:]
		}
		if got := edit(t, tt.src, e); got != tt.want {
			t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
		}
	}
}

func TestEditWorkflowLinks(t *testing.T) {
	got := edit(t, editSource, WorkflowEdit{
		DeleteLinks: []int{0},
		UpdateLinks: []LinkUpdate{{Index: 1, When: new("always")}, {Index: 2, When: new("failure")}},
	})
	want := strings.Replace(editSource, "  - { from: start, to: wait }\n", "", 1)
	want = strings.Replace(want, "  - from: wait\n    to: report\n", "  - from: wait\n    to: report\n    when: always\n", 1)
	want = strings.Replace(want, "  - { from: report, to: done }   # end\n", "  - { from: report, to: done, when: failure }   # end\n", 1)
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	// "success" is the default and removes the condition; a loop mark stays.
	src := strings.Replace(editSource, "{ from: report, to: done }", "{ from: report, to: done, when: failure, loop: true }", 1)
	got = edit(t, src, WorkflowEdit{UpdateLinks: []LinkUpdate{{Index: 2, When: new("success")}}})
	if !strings.Contains(got, "  - { from: report, to: done, loop: true }   # end\n") {
		t.Errorf("got:\n%s", got)
	}
}

func TestEditWorkflowLinkExpression(t *testing.T) {
	when := `{{ params.N > 10 && result.output != "" }}`
	got := edit(t, editSource, WorkflowEdit{UpdateLinks: []LinkUpdate{{Index: 1, When: &when}, {Index: 2, When: &when}}})
	w, err := model.ParseWorkflow("x", []byte(got))
	if err != nil {
		t.Fatalf("%v\n%s", err, got)
	}
	if w.Links[1].When != when || w.Links[2].When != when {
		t.Errorf("links %+v\n%s", w.Links, got)
	}
	if !strings.Contains(got, `  - { from: report, to: done, when: "{{ params.N > 10 && result.output != \"\" }}" }   # end`) {
		t.Errorf("flow style link not kept on one line:\n%s", got)
	}
}

func TestEditWorkflowRename(t *testing.T) {
	src := strings.Replace(editSource, "  - from: wait\n    to: report\n", "  - from: \"wait\"\n    to: report\n  - { from: wait, to: wait, loop: true }\n", 1)
	got := edit(t, src, WorkflowEdit{Rename: map[string]string{"wait": "pause"}})
	want := strings.Replace(src, "  - id: wait\n", "  - id: pause\n", 1)
	want = strings.Replace(want, "{ from: start, to: wait }", "{ from: start, to: pause }", 1)
	want = strings.Replace(want, "  - from: \"wait\"\n", "  - from: pause\n", 1)
	want = strings.Replace(want, "{ from: wait, to: wait, loop: true }", "{ from: pause, to: pause, loop: true }", 1)
	want = strings.Replace(want, "  wait:   { x: 280", "  pause:   { x: 280", 1)
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEditWorkflowSet(t *testing.T) {
	for _, tt := range []struct {
		name string
		set  SetField
		old  string
		new  string
	}{
		{"replace a value, keep its comment", SetField{ID: "wait", Field: "with.duration", Value: "5m"},
			"      duration: 1s   # short\n", "      duration: 5m   # short\n"},
		{"add a field to with", SetField{ID: "wait", Field: "with.label", Value: "x: y"},
			"      duration: 1s   # short\n", "      duration: 1s   # short\n      label: \"x: y\"\n"},
		{"add a top-level field", SetField{ID: "wait", Field: "timeout", Value: "30s"},
			"      duration: 1s   # short\n", "      duration: 1s   # short\n    timeout: 30s\n"},
		{"join timeout with a variable (E26)", SetField{ID: "wait", Field: "joinTimeout", Value: "${JOIN_WAIT}"},
			"      duration: 1s   # short\n", "      duration: 1s   # short\n    joinTimeout: ${JOIN_WAIT}\n"},
		{"create with", SetField{ID: "start", Field: "with.note", Value: "${GREETING}"},
			"    type: core.start\n", "    type: core.start\n    with:\n      note: ${GREETING}\n"},
		{"create retry", SetField{ID: "start", Field: "retry.attempts", Value: float64(3)},
			"    type: core.start\n", "    type: core.start\n    retry:\n      attempts: 3\n"},
		{"booleans", SetField{ID: "start", Field: "continueOnError", Value: true},
			"    type: core.start\n", "    type: core.start\n    continueOnError: true\n"},
		{"multi-line text as literal block", SetField{ID: "wait", Field: "with.duration", Value: "a\n\nb\n"},
			"      duration: 1s   # short\n", "      duration: |\n        a\n\n        b\n"},
		{"replace a literal block", SetField{ID: "report", Field: "with.message", Value: "one line"},
			"      message: |\n        line one\n        line two\n", "      message: one line\n"},
		{"quote texts YAML would read differently", SetField{ID: "report", Field: "with.message", Value: "true"},
			"      message: |\n        line one\n        line two\n", "      message: \"true\"\n"},
		{"remove the last entry removes with", SetField{ID: "wait", Field: "with.duration"},
			"    with:\n      duration: 1s   # short\n", ""},
		{"removing a missing field changes nothing", SetField{ID: "wait", Field: "timeout"}, "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := edit(t, editSource, WorkflowEdit{Set: []SetField{tt.set}})
			want := strings.Replace(editSource, tt.old, tt.new, 1)
			if got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}

	// Two entries in "with": only the one is removed.
	src := strings.Replace(editSource, "      duration: 1s   # short\n", "      duration: 1s   # short\n      note: x\n", 1)
	got := edit(t, src, WorkflowEdit{Set: []SetField{{ID: "wait", Field: "with.note"}}})
	if got != editSource {
		t.Errorf("got:\n%s", got)
	}
	// The comment after a quoted value is kept as well.
	src = strings.Replace(editSource, "      duration: 1s   # short\n", "      duration: \"1s # x\"  # short\n", 1)
	got = edit(t, src, WorkflowEdit{Set: []SetField{{ID: "wait", Field: "with.duration", Value: "2s"}}})
	if !strings.Contains(got, "      duration: 2s  # short\n") {
		t.Errorf("got:\n%s", got)
	}
	// "with: {}" is replaced.
	src = strings.Replace(editSource, "    type: core.start\n", "    type: core.start\n    with: {}\n", 1)
	got = edit(t, src, WorkflowEdit{Set: []SetField{{ID: "start", Field: "with.a", Value: "b"}}})
	if !strings.Contains(got, "    type: core.start\n    with:\n      a: b\n") {
		t.Errorf("got:\n%s", got)
	}
}

func TestEditWorkflowWithFieldErrors(t *testing.T) {
	// A workflow with an invalid field can still be edited, e.g. to fix the field.
	src := strings.Replace(editSource, "      duration: 1s   # short\n", "      duration: 1s   # short\n    timeout: 5 mins\n", 1)
	got := edit(t, src, WorkflowEdit{Set: []SetField{{ID: "wait", Field: "timeout", Value: "5m"}}})
	if !strings.Contains(got, "    timeout: 5m\n") {
		t.Errorf("got:\n%s", got)
	}
	if _, err := model.ParseWorkflow("x", []byte(got)); err != nil {
		t.Errorf("result does not parse: %v", err)
	}
}

func TestEditWorkflowLinkFlags(t *testing.T) {
	got := edit(t, editSource, WorkflowEdit{UpdateLinks: []LinkUpdate{{Index: 2, Loop: new(true)}, {Index: 0, Disabled: new(true)}}})
	want := strings.Replace(editSource, "  - { from: report, to: done }   # end\n", "  - { from: report, to: done, loop: true }   # end\n", 1)
	want = strings.Replace(want, "  - { from: start, to: wait }\n", "  - { from: start, to: wait, disabled: true }\n", 1)
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	got = edit(t, got, WorkflowEdit{UpdateLinks: []LinkUpdate{{Index: 0, Disabled: new(false)}}})
	if !strings.Contains(got, "  - { from: start, to: wait }\n") {
		t.Errorf("got:\n%s", got)
	}
}

func TestEditWorkflowSetWorkflow(t *testing.T) {
	for _, tt := range []struct {
		name     string
		field    WorkflowField
		old, new string
	}{
		{"description after the header", WorkflowField{Field: "description", Value: "Runs at night"},
			"apiVersion: runnel/v1\n", "apiVersion: runnel/v1\ndescription: Runs at night\n"},
		{"settings before the actions", WorkflowField{Field: "settings.maxConcurrentRuns", Value: float64(1)},
			"apiVersion: runnel/v1\nactions:\n", "apiVersion: runnel/v1\nsettings:\n  maxConcurrentRuns: 1\nactions:\n"},
		{"error workflow (S72b)", WorkflowField{Field: "settings.onError", Value: "none"},
			"apiVersion: runnel/v1\nactions:\n", "apiVersion: runnel/v1\nsettings:\n  onError: none\nactions:\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := edit(t, editSource, WorkflowEdit{SetWorkflow: []WorkflowField{tt.field}})
			if want := strings.Replace(editSource, tt.old, tt.new, 1); got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
	// Existing settings get a further entry; removing the description removes its lines.
	src := strings.Replace(editSource, "apiVersion: runnel/v1\n", "apiVersion: runnel/v1\ndescription: |\n  two\n  lines\nsettings:\n  timeout: 2h\n", 1)
	got := edit(t, src, WorkflowEdit{SetWorkflow: []WorkflowField{{Field: "settings.maxConcurrentRuns", Value: float64(2)}}})
	if !strings.Contains(got, "settings:\n  timeout: 2h\n  maxConcurrentRuns: 2\nactions:") {
		t.Errorf("got:\n%s", got)
	}
	got = edit(t, src, WorkflowEdit{SetWorkflow: []WorkflowField{{Field: "description"}}})
	if got != strings.Replace(src, "description: |\n  two\n  lines\n", "", 1) {
		t.Errorf("got:\n%s", got)
	}
	for _, e := range []WorkflowEdit{
		{SetWorkflow: []WorkflowField{{Field: "kind", Value: "x"}}},
		{SetWorkflow: []WorkflowField{{Field: "name", Value: "a"}, {Field: "description", Value: "b"}}},
	} {
		if _, err := EditWorkflow("x.workflow.yaml", []byte(editSource), e); err == nil {
			t.Errorf("%+v: no error", e)
		}
	}
}

func edit(t *testing.T, src string, e WorkflowEdit) string {
	t.Helper()
	out, err := EditWorkflow("x.workflow.yaml", []byte(src), e)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// A layout in braces is written with one line per entry once a position changes; the
// other positions stay.
func TestEditWorkflowFlowLayout(t *testing.T) {
	head := "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - id: start\n    type: core.start\n  - id: a\n    type: core.log\n"
	for name, layout := range map[string]string{
		"one line":      "layout: { start: { x: 1, y: -2.5 }, a: { x: 3, y: 4 } }\n",
		"several lines": "layout: {\n  start: { x: 1, y: -2.5 },\n  a: { x: 3,\n    y: 4 }\n}\n",
	} {
		for _, end := range []string{"", "links: []\n"} {
			src := head + layout + end
			for what, c := range map[string]struct {
				edit WorkflowEdit
				want string
			}{
				"delete": {WorkflowEdit{Delete: []string{"a"}}, "layout:\n  start: { x: 1, y: -2.5 }\n"},
				"move":   {WorkflowEdit{Move: map[string]model.Point{"a": {X: 5, Y: 6}}}, "layout:\n  start: { x: 1, y: -2.5 }\n  a: { x: 5, y: 6 }\n"},
				"add": {WorkflowEdit{Add: []NewAction{{ID: "b", Type: "core.log"}}, Move: map[string]model.Point{"b": {X: 7, Y: 8}}},
					"layout:\n  start: { x: 1, y: -2.5 }\n  a: { x: 3, y: 4 }\n  b: { x: 7, y: 8 }\n"},
				"nothing": {WorkflowEdit{Set: []SetField{{ID: "a", Field: "description", Value: "x"}}}, layout},
				"all":     {WorkflowEdit{Delete: []string{"a", "start"}}, ""},
			} {
				got := edit(t, src, c.edit)
				if !strings.HasSuffix(got, c.want+end) || c.want == "" && strings.Contains(got, "layout") {
					t.Errorf("%s, %s:\n%s", name, what, got)
				}
			}
		}
	}
}

// Texts over several lines are read back as they were given.
func TestEditWorkflowMultilineText(t *testing.T) {
	for _, text := range multilineTexts {
		checkMultiline(t, text)
	}
}

var multilineTexts = []string{"a\nb", "a\nb\n", "\n    a", "\n  <p>\n  </p>\n", "\n  indented\nplain", "\n", "\n\n", "a\n  ", "a\n  \nb", "a \nb ", " a\nb", "a\n\tb", "a\n# b\n", "a\r\nb"}

func checkMultiline(t *testing.T, text string) {
	t.Helper()
	const src = "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - id: a\n    type: core.log\n    with:\n      message: x\n  - id: b\n    type: core.log\n"
	out, err := EditWorkflow("x.workflow.yaml", []byte(src), WorkflowEdit{Set: []SetField{{ID: "a", Field: "with.message", Value: text}}})
	if err != nil {
		t.Fatalf("%q: %v", text, err)
	}
	w, problems := model.ReadWorkflow("x.workflow.yaml", out) // the text may be an invalid expression
	if w == nil || len(w.Actions) != 2 || w.Actions[0].With["message"] != text {
		t.Errorf("%q is read back differently: %v\n%s", text, problems, out)
	}
}
