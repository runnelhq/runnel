package transform

import (
	"slices"
	"testing"

	"github.com/runnelhq/runnel/internal/record"
)

// Every target gets the record as it was emitted, also if the one before changed its
// record at once.
func TestEmitToAllGivesEachTargetItsOwnRecord(t *testing.T) {
	var got []any
	out := NewOutput("x", nil, nil).WithTargets(func(_ string, r record.Record) error {
		v, _ := r.Get("v")
		got = append(got, v)
		r.Set("v", "changed")
		return nil
	})
	if err := out.EmitToAll([]string{"a", "b", "c"}, record.New(record.Field{Name: "v", Value: "as emitted"})); err != nil {
		t.Fatal(err)
	}
	if want := []any{"as emitted", "as emitted", "as emitted"}; !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
}
