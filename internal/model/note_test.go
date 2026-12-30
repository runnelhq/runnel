package model

import (
	"strings"
	"testing"
)

func TestNotes(t *testing.T) {
	heads := map[string]string{
		"w.workflow.yaml": "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - id: a\n    type: core.start\n",
		"p.pipeline.yaml": "kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n  - id: a\n    type: core.dummy\n",
		"a.action.yaml":   "kind: Action\napiVersion: runnel/v1\nlabel: A\nactions:\n  - id: a\n    type: core.start\n",
	}
	read := func(name, text string) ([]Note, error) {
		switch {
		case strings.HasPrefix(name, "w."):
			w, err := ReadWorkflow(name, []byte(text))
			return w.Notes, err
		case strings.HasPrefix(name, "p."):
			p, err := ReadPipeline(name, []byte(text))
			return p.Notes, err
		}
		c, err := ReadCompositeAction(name, []byte(text))
		return c.Content.Notes, err
	}
	for name, head := range heads {
		notes, err := read(name, head+"notes:\n  - x: 40\n    y: -8\n    style: warning\n    text: \"**Locked** {{ no expression }}\"\n")
		if err != nil || len(notes) != 1 || notes[0] != (Note{X: 40, Y: -8, Style: "warning", Text: "**Locked** {{ no expression }}"}) {
			t.Errorf("%s: %+v %v", name, notes, err)
		}
		for want, note := range map[string]string{
			`note #1: unknown style "hint" (expected info, warning)`: "  - x: 1\n    y: 2\n    style: hint\n    text: a\n",
			"note #1: invalid width 5 (40 to 4000 pixels)":           "  - { x: 1, y: 2, width: 5, text: a }\n",
			"note #1: invalid height -1":                             "  - { x: 1, y: 2, height: -1, text: a }\n",
			"note #1: the text is too long":                          "  - { x: 1, y: 2, text: " + strings.Repeat("a", MaxNoteText+1) + " }\n",
			"too many notes (more than 100)":                         strings.Repeat("  - { x: 1, y: 2, text: a }\n", MaxNotes+1),
		} {
			if _, err := read(name, head+"notes:\n"+note); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%s: got %v, want %q", name, err, want)
			}
		}
	}
}
