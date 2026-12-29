package actions

import (
	"slices"
	"testing"

	"github.com/runnelhq/runnel/internal/action"
)

// Every built-in action says whether it acts outside the run (ADR 0033): a test runs it
// only with a mock or allowExternal. The lists make a change a conscious decision.
func TestReach(t *testing.T) {
	inside := []string{"core.abort", "core.check", "core.dummy", "core.get-state", "core.log", "core.script", "core.set", "core.set-state", "core.start", "core.success", "core.wait"}
	byContent := []string{"core.run-pipeline", "core.run-workflow"}
	r := Builtin()
	for _, typ := range r.Types() {
		d, _ := r.Lookup(typ)
		want := action.Outside
		switch {
		case slices.Contains(inside, typ):
			want = action.Inside
		case slices.Contains(byContent, typ):
			want = action.ByContent
		}
		if d.Reach != want {
			t.Errorf("%s: reach = %d, want %d", typ, d.Reach, want)
		}
		if desc, _ := r.Descriptor(typ); desc.External != (want != action.Inside) {
			t.Errorf("%s: descriptor external = %v", typ, desc.External)
		}
	}
}
