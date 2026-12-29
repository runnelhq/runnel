package check

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
)

func TestStateKeys(t *testing.T) {
	dir := t.TempDir()
	for name, keys := range map[string][]string{"a": {"shared", "own"}, "b": {"shared", "own-b", "${KEY}"}, "c": {"twice", "twice", "${KEY}", "x.{{ row }}"}} {
		text := "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n"
		for i, key := range keys {
			text += "  - { id: s" + string(rune('0'+i)) + `, type: core.set-state, with: { key: "` + key + `", value: 1 } }` + "\n"
		}
		if err := os.WriteFile(filepath.Join(dir, name+".workflow.yaml"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	blocks, err := model.ScanProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := StateKeys(blocks)
	want := []string{
		`state "shared" is also set by b.workflow.yaml; a key belongs to the whole project, so they replace each other's value`,
		`state "shared" is also set by a.workflow.yaml; a key belongs to the whole project, so they replace each other's value`,
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i, e := range got {
		if e.Msg != want[i] || e.Severity != model.SeverityWarning || e.Pos.Line != 5 {
			t.Errorf("%d: %+v, want %q", i, e, want[i])
		}
	}
	if StateKeys(nil) != nil {
		t.Error("without a project")
	}
}
