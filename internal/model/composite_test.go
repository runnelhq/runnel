package model

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCompositeActionGolden parses every file in testdata/action/{valid,invalid} and
// compares the result (as JSON, or the error messages) with a .golden file.
func TestCompositeActionGolden(t *testing.T) {
	for _, dir := range []string{"valid", "invalid"} {
		files, err := filepath.Glob(filepath.Join("testdata", "action", dir, "*.action.yaml"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no test files in %s (%v)", dir, err)
		}
		for _, file := range files {
			name := filepath.Base(file)
			t.Run(dir+"/"+name, func(t *testing.T) {
				data, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				c, err := ParseCompositeAction(name, data)
				var got []byte
				if dir == "valid" {
					if err != nil {
						t.Fatalf("unexpected error:\n%v", err)
					}
					if errs := c.Validate(); len(errs) > 0 {
						t.Fatalf("unexpected problems in the content:\n%v", errs)
					}
					if got, err = json.MarshalIndent(c, "", "  "); err != nil {
						t.Fatal(err)
					}
				} else {
					if err == nil {
						t.Fatal("expected an error, got none")
					}
					if _, ok := errors.AsType[Errors](err); !ok {
						t.Fatalf("error is %T, want Errors", err)
					}
					got = []byte(err.Error())
				}
				compareGolden(t, strings.TrimSuffix(file, ".action.yaml")+".golden", append(got, '\n'))
			})
		}
	}
}

// TestCompositeActionContent checks that the content is a workflow whose messages point
// into the file of the composite action.
func TestCompositeActionContent(t *testing.T) {
	c, err := ParseCompositeAction("dir/send.action.yaml", []byte(`apiVersion: runnel/v1
kind: Action
label: Send
actions:
  - { id: start, type: core.start }
  - { id: log, type: core.log }
links:
  - { from: start, to: missing }
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "send" || c.Content.Name != "send" || len(c.Content.Actions) != 2 {
		t.Fatalf("name %q, content %+v", c.Name, c.Content)
	}
	errs := c.Validate()
	if !strings.Contains(errs.Error(), "dir/send.action.yaml:8:24: link #1 (start → missing): unknown action") {
		t.Fatalf("problems of the content = %v, want them at the link in the file", errs)
	}
	if e := c.ErrorAt("$.actions[1].type", "bad"); !strings.HasPrefix(e.Error(), "dir/send.action.yaml:6:") {
		t.Errorf("ErrorAt = %v", e)
	}
	if c.File() != "dir/send.action.yaml" {
		t.Errorf("File = %q", c.File())
	}
}

// TestWorkflowWithHint checks the hint for with in a workflow (ADR 0034).
func TestWorkflowWithHint(t *testing.T) {
	_, err := ParseWorkflow("w.workflow.yaml", []byte(`apiVersion: runnel/v1
kind: Workflow
actions:
  - { id: start, type: core.start }
  - { id: log, type: core.log, with: { message: "{{ with.x }}" } }
links:
  - { from: start, to: log }
`))
	if err == nil || !strings.Contains(err.Error(), "unknown name with; with is only available in composite actions") {
		t.Fatalf("error = %v", err)
	}
}
