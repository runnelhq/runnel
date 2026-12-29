package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// runnel run stores the values of core.set-state next to the history, also without one;
// --no-state only reads them (S104a).
func TestRunState(t *testing.T) {
	dir, hist := historyProject(t, "")
	file := filepath.Join(dir, "workflows", "count.workflow.yaml")
	writeFile(t, file, `kind: Workflow
apiVersion: runnel/v1
outputs:
  - { name: N, type: int, value: "{{ results.get.output.value }}" }
actions:
  - { id: start, type: core.start }
  - { id: get, type: core.get-state, with: { key: n, type: int, default: 0 } }
  - { id: set, type: core.set-state, with: { key: n, value: "{{ results.get.output.value + 1 }}" } }
links:
  - { from: start, to: get }
  - { from: get, to: set }
`)
	for i, x := range []struct {
		args []string
		want string
	}{
		{nil, "output N = 0"},
		{[]string{"--history", "none"}, "output N = 1"},
		{[]string{"--no-state"}, `state "n" not saved: --no-state`},
		{nil, "output N = 2"},
	} {
		code, out, errOut := run(t, append(append([]string{"run", "--history-dir", hist}, x.args...), file)...)
		if code != 0 || !strings.Contains(out, x.want) {
			t.Errorf("%d: %d %s\n%s, want %q", i, code, errOut, out, x.want)
		}
	}
	if found, _ := filepath.Glob(filepath.Join(hist, "*", "state.db")); len(found) != 1 {
		t.Errorf("files %v", found)
	}
}
