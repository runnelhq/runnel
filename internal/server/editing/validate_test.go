package editing

import (
	"slices"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/schema"
)

func TestTypeText(t *testing.T) {
	for _, c := range [][3]string{
		{"file: folder to watch; http: path of the address", "http", "Path of the address"},
		{"file: folder to watch; http: path of the address", "file", "Folder to watch"},
		{"cron, interval, file: what happens while the previous run still runs", "interval", "What happens while the previous run still runs"},
		{"Values of the target; empty: none", "cron", "Values of the target; empty: none"},
	} {
		if got := typeText(c[0], c[1]); got != c[2] {
			t.Errorf("%q for %s: %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

// The descriptions of the fields under with: name the trigger types of model.TriggerFields
// where they name types at all, so that each variant gets its text (typeText) and no
// field is described for a type that does not use it.
func TestTriggerFieldTexts(t *testing.T) {
	sc, err := schema.ForFile(model.Trigger{})
	if err != nil {
		t.Fatal(err)
	}
	with, ok := sc.Properties.Lookup("with")
	if !ok {
		t.Fatal("no with")
	}
	usedBy := map[string][]string{}
	for _, typ := range model.TriggerTypes() {
		for _, f := range model.TriggerFields(typ) {
			usedBy[f] = append(usedBy[f], typ)
		}
	}
	for _, p := range with.Properties {
		if usedBy[p.Name] == nil {
			t.Errorf("%s is used by no trigger type", p.Name)
			continue
		}
		var named []string
		for part := range strings.SplitSeq(p.Schema.Description, "; ") {
			if m := typePrefix.FindString(part); m != "" {
				named = append(named, strings.Split(strings.TrimSuffix(m, ": "), ", ")...)
			}
		}
		if named == nil {
			continue // the same text for all types
		}
		slices.Sort(named)
		want := slices.Sorted(slices.Values(usedBy[p.Name]))
		if !slices.Equal(slices.Compact(named), want) {
			t.Errorf("%s: description names %v, used by %v", p.Name, named, want)
		}
	}
}
