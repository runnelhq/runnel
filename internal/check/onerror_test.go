package check

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
)

func TestCheckOnError(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		t.Helper()
		file := filepath.Join(dir, "workflows", name)
		_ = os.MkdirAll(filepath.Dir(file), 0o755)
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return file
	}
	head := "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n"
	write("ok.workflow.yaml", head+"parameters:\n  - { name: FAILED_RUN, type: string, required: true }\n  - { name: X, default: a }\n")
	write("extra.workflow.yaml", head+"parameters:\n  - { name: TO, required: true }\n")
	write("typed.workflow.yaml", head+"parameters:\n  - { name: FAILED_STARTED, type: int }\n")
	write("self.workflow.yaml", head)
	_ = os.MkdirAll(filepath.Join(dir, "pipelines"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, "pipelines", "count.pipeline.yaml"), []byte("kind: Pipeline\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	blocks, err := model.ScanProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	at := func(path, format string, args ...any) *model.Error {
		return &model.Error{Path: path, Msg: fmt.Sprintf(format, args...)}
	}
	warn := func(path, format string, args ...any) *model.Error {
		return &model.Error{Path: path, Severity: model.SeverityWarning, Msg: fmt.Sprintf(format, args...)}
	}
	for _, c := range []struct{ value, self, want string }{
		{"ok", "", ""},
		{"none", "self", ""},
		{"missing", "", `onError: unknown workflow "missing"`},
		{"extr", "", `onError: unknown workflow "extr" (did you mean "extra"?)`},
		{"count", "", `onError: unknown workflow "count" (count is a pipeline)`},
		{"extra", "", "error workflow extra: required parameter TO is not given; an error workflow only gets FAILED_RUN"},
		{"typed", "", "parameter FAILED_STARTED must be of type string, not int"},
		{"self", "self", "warning: onError names this workflow itself; it is ignored here"},
		// The syntax is checked with the file.
		{"workflows/ok.workflow.yaml", "", ""},
	} {
		got := ""
		for _, e := range OnError(at, warn, c.value, blocks, c.self) {
			if e.Path != "$.settings.onError" {
				t.Errorf("%s: path %s", c.value, e.Path)
			}
			if e.Severity == model.SeverityWarning {
				got += "warning: "
			}
			got += e.Msg
		}
		if c.want == "" && got != "" || !strings.Contains(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.value, got, c.want)
		}
	}
}
