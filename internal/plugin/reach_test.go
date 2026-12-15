package plugin

import (
	"testing"

	"github.com/runnelhq/runnel/internal/action"
)

// TestDescribeExternal: a type of a plugin acts outside the run unless describe says
// "external": false (ADR 0033).
func TestDescribeExternal(t *testing.T) {
	raw := []byte(`{"actions":[{"type":"x.a"},{"type":"x.b","external":false},{"type":"x.c","external":true}],
		"transforms":[{"type":"x.t"},{"type":"x.u","external":false}]}`)
	d, err := decodeDescription(raw)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{true, false, true} {
		if got := d.Actions[i].External; got != want {
			t.Errorf("action %s: external = %v, want %v", d.Actions[i].Type, got, want)
		}
	}
	for i, want := range []bool{true, false} {
		if got := d.Transforms[i].External; got != want {
			t.Errorf("transform %s: external = %v, want %v", d.Transforms[i].Type, got, want)
		}
	}
	if reachOf(true) != action.Outside || reachOf(false) != action.Inside {
		t.Error("reachOf does not map external to the reach")
	}
	if _, err := decodeDescription([]byte(`{"actions":{}}`)); err == nil {
		t.Error("an invalid answer is accepted")
	}
}
