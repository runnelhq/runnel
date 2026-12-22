package yamledit

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
)

// multilineValues are texts over several lines in every style of YAML, and lists and
// mappings in brackets, as the value of message. Each ends with the last line of the value.
var multilineValues = map[string]string{
	"plain":                 "first line\n        second line\n\n        third",
	"double quotes":         "\"first line\n        second: line\n\n        # no comment\"",
	"double, own line":      "\n        \"first line\n        second line\"",
	"double, escaped break": "\"first\\\n        second\\n\"",
	"single quotes":         "'first line\n        it''s the second'",
	"with a comment":        "\"first line\n        second line\"  # why",
	"literal":               "|\n        select *\n\n        from t",
	"literal, stripped":     "|-\n        select *\n        from t",
	"literal, kept":         "|+\n        select *\n        from t\n\n",
	"literal, empty":        "|",
	"folded":                ">\n        first\n        still first\n\n        second",
	"folded, stripped":      ">-\n        first\n\n        second\n\n        third",
	"list":                  "[\n          1,\n          2\n        ]",
	"mapping":               "{ a: 1,\n          b: { c: 2 }\n        }",
	"anchor":                "&m \"first\n        second\"",
}

// Every edit next to a value over several lines keeps this value and has its effect.
func TestEditNextToMultiline(t *testing.T) {
	const name = "w.workflow.yaml"
	steps := func(w *model.Workflow) (ids []string) {
		for _, a := range w.Actions {
			ids = append(ids, a.ID)
		}
		return ids
	}
	read := func(t *testing.T, text string) *model.Workflow {
		t.Helper()
		w, problems := model.ReadWorkflow(name, []byte(text))
		if w == nil {
			t.Fatalf("cannot be read: %v\n%s", problems, text)
		}
		return w
	}
	message := func(w *model.Workflow, id string) string {
		for _, a := range w.Actions {
			if a.ID == id {
				return fmt.Sprintf("%#v", a.With["message"])
			}
		}
		return "no step " + id
	}
	for style, value := range multilineValues {
		for _, last := range []bool{false, true} { // whether message is the last field of the step
			after := "\n      level: info"
			if last {
				after = ""
			}
			src := "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - id: start\n    type: core.start\n  - id: a\n    type: core.log\n    with:\n      message: " +
				value + after + "\n  - id: z\n    type: core.log\nlinks:\n  - { from: start, to: a }\n"
			// The step with the text as the last one of the file, too.
			end := strings.Replace(src, "\n  - id: z\n    type: core.log", "", 1)
			for _, text := range []string{src, end, strings.ReplaceAll(src, "\n", "\r\n")} {
				before := read(t, text)
				for edit, c := range map[string]struct {
					edit  WorkflowEdit
					check func(w *model.Workflow) bool
				}{
					"set timeout": {WorkflowEdit{Set: []SetField{{ID: "a", Field: "timeout", Value: "5s"}}},
						func(w *model.Workflow) bool {
							return w.Actions[1].Timeout == "5s" && message(w, "a") == message(before, "a")
						}},
					"set another field": {WorkflowEdit{Set: []SetField{{ID: "a", Field: "with.note", Value: "n"}}},
						func(w *model.Workflow) bool {
							return w.Actions[1].With["note"] == "n" && message(w, "a") == message(before, "a")
						}},
					"set the field": {WorkflowEdit{Set: []SetField{{ID: "a", Field: "with.message", Value: "NEW"}}},
						func(w *model.Workflow) bool {
							return w.Actions[1].With["message"] == "NEW" && slices.Equal(steps(w), steps(before))
						}},
					"add a step": {WorkflowEdit{Add: []NewAction{{ID: "b", Type: "core.log"}}},
						func(w *model.Workflow) bool {
							return slices.Equal(steps(w), append(steps(before), "b")) && message(w, "a") == message(before, "a")
						}},
					"add a link": {WorkflowEdit{AddLinks: []model.Link{{From: "a", To: "start"}}},
						func(w *model.Workflow) bool { return len(w.Links) == 2 && message(w, "a") == message(before, "a") }},
				} {
					out, err := EditWorkflow(name, []byte(text), c.edit)
					if err != nil {
						t.Errorf("%s, %s: %v", style, edit, err)
						continue
					}
					if w := read(t, string(out)); !c.check(w) {
						t.Errorf("%s (last field %v), %s:\n%s", style, last, edit, out)
					}
				}
				out, err := EditWorkflow(name, []byte(text), WorkflowEdit{Delete: []string{"a"}})
				if err != nil {
					t.Errorf("%s, delete: %v", style, err)
				} else if w := read(t, string(out)); slices.Contains(steps(w), "a") || len(w.Actions) != len(before.Actions)-1 {
					t.Errorf("%s, delete:\n%s", style, out)
				}
			}
		}
	}
}

// The comment after a value stays when the value changes, also with escaped quotes.
func TestSetKeepsCommentAfterQuotes(t *testing.T) {
	for _, value := range []string{`"C:\\data\\"`, `'it''s'`, `"a \"b\""`, `''`, `""`, `"a"`, `a`} {
		src := "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - id: a\n    type: core.log\n    with:\n      message: " + value + "  # why\n"
		out, err := EditWorkflow("w.workflow.yaml", []byte(src), WorkflowEdit{Set: []SetField{{ID: "a", Field: "with.message", Value: "NEW"}}})
		if err != nil || !strings.Contains(string(out), "message: NEW  # why\n") {
			t.Errorf("%s: %v\n%s", value, err, out)
		}
	}
}
