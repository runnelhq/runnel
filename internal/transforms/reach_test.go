package transforms

import (
	"slices"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/schema"
)

// Every built-in transform says whether it acts outside the run (ADR 0033); inputs that
// read the file in path say so, a test may give another file there.
func TestReach(t *testing.T) {
	fileSources := []string{"csv.input", "excel.input", "json.input", "xml.input"}
	r := Builtin()
	for _, typ := range r.Types() {
		d, _ := r.Lookup(typ)
		// core.* works on the records of the run (core.log only logs them); the other
		// namespaces read or write files, databases or answer a caller.
		want := action.Outside
		switch {
		case typ == "core.run-pipeline", typ == "core.pipeline-executor", typ == "core.workflow-executor": // what its pipeline or workflow does (ADR 0021)
			want = action.ByContent
		case strings.HasPrefix(typ, "core."):
			want = action.Inside
		}
		if d.Reach != want {
			t.Errorf("%s (%s): reach = %d, want %d", typ, d.Category, d.Reach, want)
		}
		if d.FileSource != slices.Contains(fileSources, typ) {
			t.Errorf("%s: file source = %v", typ, d.FileSource)
		}
		if d.FileSource {
			desc, _ := r.Descriptor(typ)
			if !desc.FileSource || !slices.ContainsFunc(desc.Schema.Properties, func(p schema.Property) bool { return p.Name == "path" }) {
				t.Errorf("%s: a file source needs the field path", typ)
			}
		}
	}
}
