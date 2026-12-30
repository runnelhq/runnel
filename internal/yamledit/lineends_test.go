package yamledit

import (
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
)

// YAML ends a line at a single CR, the line editor does not: such files are refused
// instead of failing or changing the wrong line. CRLF stays allowed.
func TestSingleCarriageReturn(t *testing.T) {
	const wf = "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - id: start\n    type: core.start\n  - id: a\n    type: core.log\n"
	const file = "kind: Connection\napiVersion: runnel/v1\ntype: sqlite\n"
	const records = "kind: Test\napiVersion: runnel/v1\npipeline: p\nexpect:\n  out:\n    records: []\n"
	calls := map[string]struct {
		text string
		do   func(data []byte) error
	}{
		"copy": {wf, func(d []byte) error { _, err := CopyWorkflow("w.workflow.yaml", d, []string{"a"}, nil); return err }},
		"edit": {wf, func(d []byte) error {
			_, err := EditWorkflow("w.workflow.yaml", d, WorkflowEdit{Move: map[string]model.Point{"a": {X: 1, Y: 2}}})
			return err
		}},
		"extract": {wf, func(d []byte) error {
			_, err := ExtractWorkflow("w.workflow.yaml", d, Extract{IDs: []string{"a"}, Name: "moved", Label: "Moved"})
			return err
		}},
		"paste": {wf, func(d []byte) error { _, err := readClip(string(d), "actions", "workflow"); return err }},
		"form": {file, func(d []byte) error {
			_, _, err := EditFile(model.KindConnection, "c.connection.yaml", d, FileField{Field: "description", Value: "x"})
			return err
		}},
		"records": {records, func(d []byte) error {
			_, err := SetTestRecords("t.test.yaml", d, "out", nil)
			return err
		}},
	}
	for name, c := range calls {
		t.Run(name, func(t *testing.T) {
			if err := c.do([]byte(strings.ReplaceAll(c.text, "\n", "\r\n"))); err != nil {
				t.Errorf("CRLF: %v", err)
			}
			for want, text := range map[string]string{
				"line 1 ": strings.ReplaceAll(c.text, "\n", "\r"),
				"line 2 ": strings.Replace(c.text, "runnel/v1\n", "runnel/v1\r", 1),
			} {
				if err := c.do([]byte(text)); err == nil || !strings.Contains(err.Error(), want+"ends with a single carriage return") {
					t.Errorf("%q: got %v", text, err)
				}
			}
		})
	}
}
