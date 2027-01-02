package yamledit

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/runnelhq/runnel/internal/model"
)

// FuzzPaste: pasted text (E16) never makes the editor panic, and what it accepts leaves a
// readable file.
func FuzzPaste(f *testing.F) {
	f.Add("transforms:\n  - id: a\n    type: core.dummy\nlinks:\n  - { from: a, to: a }\nlayout:\n  a: { x: 1, y: 2 }\n")
	f.Add("actions:\n  - id: x\n    type: core.log\n")
	f.Add("notes:\n  - { x: 1, y: 2, text: a }\n")
	f.Add("transforms:\n  - { id: a, type: core.switch, with: { cases: [ { to: a } ] } }\n")
	pipeline := []byte("kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n  - id: a\n    type: core.dummy\n")
	action := []byte("kind: Action\napiVersion: runnel/v1\nlabel: A\nactions:\n  - id: x\n    type: core.start\n")
	f.Fuzz(func(t *testing.T, text string) {
		out, _, err := PastePipeline("p.pipeline.yaml", pipeline, Paste{Text: text})
		if err == nil {
			if p, _ := model.ReadPipeline("p.pipeline.yaml", out); p == nil {
				t.Fatalf("accepted %q, but the result cannot be read:\n%s", text, out)
			}
		}
		out, _, err = PasteAction("a.action.yaml", action, Paste{Text: text})
		if err == nil {
			if c, _ := model.ReadCompositeAction("a.action.yaml", out); c == nil {
				t.Fatalf("accepted %q, but the composite action cannot be read:\n%s", text, out)
			}
		}
	})
}

// FuzzExtractSelection: moving a selection into a building block (E45) never makes the editor
// panic, and what it accepts gives two readable files.
func FuzzExtractSelection(f *testing.F) {
	f.Add(extractSmall, "b")
	f.Add(extractSmall, "a,b")
	f.Add("kind: Workflow\napiVersion: runnel/v1\nactions:\n  - id: start\n    type: core.start\n  - id: x\n    type: core.log\n    with:\n      message: ${A}{{ params.B }}\n", "x")
	f.Add("actions:\r[{id: a}]", "a")
	f.Fuzz(func(t *testing.T, text, ids string) {
		res, err := ExtractWorkflow("w.workflow.yaml", []byte(text), Extract{IDs: strings.Split(ids, ","), Name: "moved", Label: "Moved"})
		if err != nil {
			return
		}
		if w, _ := model.ReadWorkflow("w.workflow.yaml", []byte(res.Workflow)); w == nil {
			t.Fatalf("accepted, but the workflow cannot be read:\n%s", res.Workflow)
		}
		if c, _ := model.ReadCompositeAction("moved.action.yaml", []byte(res.Action)); c == nil {
			t.Fatalf("accepted, but the building block cannot be read:\n%s", res.Action)
		}
	})
}

// FuzzInsertField: inserting a field never makes the editor panic, keeps all other lines but
// one, and the part to select lies in the text.
func FuzzInsertField(f *testing.F) {
	f.Add("with:\n  a: 1\n", "with", "b", "2", "")
	f.Add("with: { a: { c: 1, }, }  # x\n", "with.a", "b", "", "map")
	f.Add("# x\r\nwith:\r\n", "with.auth.hmac", "b", "\"\"", "list")
	f.Fuzz(func(t *testing.T, text, parent, key, value, block string) {
		r, err := InsertField("a.trigger.yaml", []byte(text), NewField{Parent: parent, Key: key, Text: value, Block: block})
		if err != nil {
			return
		}
		lines := strings.Split(strings.ReplaceAll(r.Content, "\r\n", "\n"), "\n")
		if r.Line < 1 || r.Line > len(lines) || r.From < 0 || r.From > r.To || r.To > columns(lines[r.Line-1]) {
			t.Fatalf("selection %d:%d-%d is not in\n%s", r.Line, r.From, r.To, r.Content)
		}
		kept := 0
		old := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
		for _, l := range lines {
			if kept < len(old) && l == old[kept] {
				kept++
			} else if kept+1 < len(old) && l == old[kept+1] {
				kept += 2 // the line of a mapping in one line changed
			}
		}
		if kept < len(old)-1 {
			t.Fatalf("lines of\n%s\nare missing in\n%s", text, r.Content)
		}
	})
}

// FuzzMultilineText: a text set in the editor is read back exactly.
func FuzzMultilineText(f *testing.F) {
	for _, text := range multilineTexts {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if text == "" || !utf8.ValidString(text) || strings.ContainsFunc(text, func(r rune) bool { return r != '\n' && r != '\r' && r != '\t' && !unicode.IsPrint(r) }) {
			t.Skip() // the editor sends texts; an empty one removes the field
		}
		checkMultiline(t, text)
	})
}
