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
	head := "kind: Workflow\napiVersion: runnel/v1\nname: w\nactions:\n  - { id: start, type: core.start }\n"
	write("ok.workflow.yaml", head+"parameters:\n  - { name: FAILED_RUN, type: string, required: true }\n  - { name: X, default: a }\n")
	write("extra.workflow.yaml", head+"parameters:\n  - { name: TO, required: true }\n")
	write("typed.workflow.yaml", head+"parameters:\n  - { name: FAILED_STARTED, type: int }\n")
	self := write("self.workflow.yaml", head)
	at := func(path, format string, args ...any) *model.Error {
		return &model.Error{Path: path, Msg: fmt.Sprintf(format, args...)}
	}
	warn := func(path, format string, args ...any) *model.Error {
		return &model.Error{Path: path, Severity: model.SeverityWarning, Msg: fmt.Sprintf(format, args...)}
	}
	for _, c := range []struct{ value, self, want string }{
		{"workflows/ok.workflow.yaml", "", ""},
		{"none", self, ""},
		{"workflows/missing.workflow.yaml", "", "error workflow workflows/missing.workflow.yaml not found"},
		{"workflows/extra.workflow.yaml", "", "required parameter TO is not given; an error workflow only gets FAILED_RUN"},
		{"workflows/typed.workflow.yaml", "", "parameter FAILED_STARTED must be of type string, not int"},
		{"workflows/self.workflow.yaml", self, "warning: onError names this workflow itself; it is ignored here"},
	} {
		got := ""
		for _, e := range OnError(at, warn, c.value, dir, c.self) {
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
