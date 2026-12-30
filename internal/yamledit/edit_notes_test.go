package yamledit

import (
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
)

const notesWorkflow = `kind: Workflow
apiVersion: runnel/v1
actions:
  - id: start
    type: core.start
  - id: load
    type: core.log
links:
  - { from: start, to: load }
layout:
  start: { x: 40, y: 280 }
  load: { x: 264, y: 280 }
notes:
  # About the whole
  - x: 40
    y: 120 # above start
    text: |
      ### Orders
      Every hour.
  - { x: 456, y: 376, style: warning, text: Locked at night }
  - text: Folded
    width: 256
    x: 712
    y: 376
`

func TestEditNotes(t *testing.T) {
	set := func(i int, fields map[string]any) WorkflowEdit {
		return WorkflowEdit{Notes: []NoteEdit{{Op: "set", Index: i, Fields: fields}}}
	}
	for name, tc := range map[string]struct {
		edit     WorkflowEdit
		old, new string
	}{
		"move keeps comments": {set(0, map[string]any{"x": 48.0, "y": 128.0}),
			"  - x: 40\n    y: 120 # above start\n", "  - x: 48\n    y: 128 # above start\n"},
		"new fields before the text": {set(0, map[string]any{"width": 368.0, "style": "info"}),
			"# above start\n", "# above start\n    width: 368\n    style: info\n"},
		"text of several lines": {set(0, map[string]any{"text": "One\n\n- two"}),
			"    text: |\n      ### Orders\n      Every hour.\n", "    text: |-\n      One\n\n      - two\n"},
		"in braces": {set(1, map[string]any{"style": nil, "x": 460.0}),
			"  - { x: 456, y: 376, style: warning, text: Locked at night }\n", "  - x: 460\n    y: 376\n    text: Locked at night\n"},
		"field removed": {set(2, map[string]any{"width": nil}), "    width: 256\n", ""},
		"text on the first line": {set(2, map[string]any{"text": "New: text", "height": 80.0}),
			"  - text: Folded\n    width: 256\n    x: 712\n    y: 376\n", "  - text: \"New: text\"\n    width: 256\n    x: 712\n    y: 376\n    height: 80\n"},
		"delete with a step": {WorkflowEdit{Delete: []string{"load"}, Notes: []NoteEdit{{Op: "delete", Index: 1}}},
			"", ""},
		"add": {WorkflowEdit{Notes: []NoteEdit{{Op: "add", Fields: map[string]any{"x": 8.0, "y": 16.0, "text": ""}}}},
			"    x: 712\n    y: 376\n", "    x: 712\n    y: 376\n  - x: 8\n    y: 16\n    text: \"\"\n"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := EditWorkflow("w.workflow.yaml", []byte(notesWorkflow), tc.edit)
			if err != nil {
				t.Fatal(err)
			}
			want := strings.Replace(notesWorkflow, tc.old, tc.new, 1)
			if len(tc.edit.Delete) > 0 {
				want = strings.NewReplacer("  - id: load\n    type: core.log\n", "", "  - { from: start, to: load }\n", "",
					"  load: { x: 264, y: 280 }\n", "", "  - { x: 456, y: 376, style: warning, text: Locked at night }\n", "").Replace(notesWorkflow)
			}
			if string(got) != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
			if _, err := model.ParseWorkflow("w.workflow.yaml", got); len(tc.edit.Delete) == 0 && err != nil {
				t.Error(err)
			}
		})
	}
}

func TestEditNotesList(t *testing.T) {
	all := []NoteEdit{{Op: "delete", Index: 0}, {Op: "delete", Index: 1}, {Op: "delete", Index: 2}}
	got, err := EditWorkflow("w.workflow.yaml", []byte(notesWorkflow), WorkflowEdit{Notes: all})
	if err != nil || strings.Contains(string(got), "notes") {
		t.Fatalf("no empty list may be left behind: %v\n%s", err, got)
	}
	// A pipeline and a composite action without notes; the layout comes before the new list.
	add := []NoteEdit{{Op: "add", Fields: map[string]any{"x": 1.0, "y": 2.0, "width": 240.0, "text": "a"}}}
	const list = "notes:\n  - x: 1\n    y: 2\n    width: 240\n    text: a\n"
	pipeline := "kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n  - id: a\n    type: core.dummy\n"
	got, err = EditPipeline("p.pipeline.yaml", []byte(pipeline), PipelineEdit{Move: map[string]model.Point{"a": {X: 3, Y: 4}}, Notes: add})
	if want := pipeline + "layout:\n  a: { x: 3, y: 4 }\n" + list; err != nil || string(got) != want {
		t.Errorf("%v\n%s", err, got)
	}
	action := "kind: Action\napiVersion: runnel/v1\nlabel: A\nactions:\n  - id: x\n    type: core.start\n"
	got, err = EditAction("a.action.yaml", []byte(action), WorkflowEdit{Notes: add})
	if err != nil || string(got) != action+list {
		t.Errorf("%v\n%s", err, got)
	}
	// Other new keys stand before the notes.
	got, err = EditPipeline("p.pipeline.yaml", []byte(pipeline+list), PipelineEdit{Move: map[string]model.Point{"a": {X: 3, Y: 4}}})
	if err != nil || string(got) != pipeline+"layout:\n  a: { x: 3, y: 4 }\n"+list {
		t.Errorf("%v\n%s", err, got)
	}
}

func TestEditNotesRefused(t *testing.T) {
	many := make([]NoteEdit, model.MaxNotes)
	for i := range many {
		many[i] = NoteEdit{Op: "add"}
	}
	for want, notes := range map[string][]NoteEdit{
		"note #4":                {{Op: "set", Index: 3}},
		"changed twice":          {{Op: "set", Index: 1}, {Op: "delete", Index: 1}},
		"unknown change":         {{Op: "move", Index: 1}},
		`no field "color"`:       {{Op: "set", Fields: map[string]any{"color": "red"}}},
		"invalid value for x":    {{Op: "set", Fields: map[string]any{"x": nil}}},
		"invalid value for text": {{Op: "set", Fields: map[string]any{"text": 1.0}}},
		`unknown style "hint"`:   {{Op: "add", Fields: map[string]any{"style": "hint"}}},
		"invalid width":          {{Op: "set", Fields: map[string]any{"width": 5.0}}},
		"too long":               {{Op: "set", Fields: map[string]any{"text": strings.Repeat("ä", model.MaxNoteText+1)}}},
		"at most 100 notes":      many,
	} {
		if _, err := EditWorkflow("w.workflow.yaml", []byte(notesWorkflow), WorkflowEdit{Notes: notes}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", want, err)
		}
	}
	flow := strings.Split(notesWorkflow, "notes:")[0] + "notes: [{ x: 1, y: 2, text: a }]\n"
	for _, op := range []string{"add", "set", "delete"} {
		if _, err := EditWorkflow("w.workflow.yaml", []byte(flow), WorkflowEdit{Notes: []NoteEdit{{Op: op}}}); op != "delete" && err == nil {
			t.Errorf("%s in a list in brackets must be refused", op)
		}
	}
}

func TestCopyPasteNotes(t *testing.T) {
	c, err := CopyWorkflow("w.workflow.yaml", []byte(notesWorkflow), []string{"load"}, []int{1})
	want := "# Runnel: 1 action, 0 links and 1 note from w.workflow.yaml\nactions:\n  - id: load\n    type: core.log\n" +
		"layout:\n  load: { x: 264, y: 280 }\nnotes:\n  - x: 456\n    y: 376\n    style: warning\n    text: Locked at night\n"
	if err != nil || c.Text != want || c.Notes != 1 {
		t.Fatalf("%v %+v", err, c)
	}
	out, p, err := PasteWorkflow("w.workflow.yaml", []byte(notesWorkflow), Paste{Text: c.Text, At: &model.Point{X: 1000, Y: 0}})
	if err != nil {
		t.Fatal(err)
	}
	w, err := model.ParseWorkflow("w.workflow.yaml", out)
	if err != nil {
		t.Fatal(err)
	}
	if n := w.Notes[3]; p.Notes != 1 || n.X != 1192 || n.Y != 96 || n.Style != "warning" || w.Layout["load-2"] != (model.Point{X: 1000, Y: 0}) {
		t.Errorf("%+v %+v %+v", p, w.Notes, w.Layout)
	}

	// Notes alone go into any kind of file, a little away from where they were.
	c, err = CopyWorkflow("w.workflow.yaml", []byte(notesWorkflow), nil, []int{0, 0})
	if err != nil || !strings.HasPrefix(c.Text, "# Runnel: 1 note from") {
		t.Fatalf("%v %+v", err, c)
	}
	out, p, err = PastePipeline("p.pipeline.yaml", []byte("kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n  - id: a\n    type: core.dummy\n"), Paste{Text: c.Text})
	if err != nil || p.IDs == nil || len(p.IDs) != 0 || p.Notes != 1 {
		t.Fatalf("%v %+v", err, p)
	}
	pl, err := model.ParsePipeline("p.pipeline.yaml", out)
	if err != nil || pl.Notes[0] != (model.Note{X: 80, Y: 160, Text: "### Orders\nEvery hour.\n"}) {
		t.Errorf("%v %+v", err, pl)
	}
	if _, err := CopyWorkflow("w.workflow.yaml", []byte(notesWorkflow), nil, []int{3}); err == nil {
		t.Error("a note that does not exist must be refused")
	}
	if _, _, err := PasteWorkflow("w.workflow.yaml", []byte(notesWorkflow), Paste{Text: "transforms:\n  - id: a\n    type: core.dummy\nnotes:\n  - text: a\n"}); err == nil {
		t.Error("transforms do not fit into a workflow, with notes neither")
	}
}

func TestExtractNotes(t *testing.T) {
	// A reference in a note only explains: it makes no output and stays as it is.
	text := strings.Replace(notesWorkflow, "Every hour.", "See {{ results.load.output.x }}", 1)
	res, err := ExtractWorkflow("w.workflow.yaml", []byte(text), Extract{IDs: []string{"load"}, Notes: []int{2}, Name: "moved", Label: "Moved"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Outputs) != 0 || !strings.Contains(res.Workflow, "See {{ results.load.output.x }}") || strings.Contains(res.Workflow, "Folded") {
		t.Errorf("%+v\n%s", res.Outputs, res.Workflow)
	}
	if want := "notes:\n  - x: 728\n    y: 216\n    width: 256\n    text: Folded\n"; !strings.HasSuffix(res.Action, want) {
		t.Errorf("building block:\n%s", res.Action)
	}
}
