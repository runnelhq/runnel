package plugin

import (
	"slices"
	"testing"

	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// Records of a plugin for several links: a transform that changes its record at once
// does not change those of the other links.
func TestPassGivesEachLinkItsOwnRecord(t *testing.T) {
	var got []any
	out := transform.NewOutput("p", nil, nil).WithTargetIDs([]string{"a", "b", "rest"}).
		WithTargets(func(_ string, r record.Record) error {
			v, _ := r.Get("v")
			got = append(got, v)
			r.Set("v", int64(2))
			return nil
		})
	m := emitMsg{to: "main", recs: []record.Record{record.New(record.Field{Name: "v", Value: int64(1)})}}
	if err := pass(m, out, []string{"rest"}); err != nil {
		t.Fatal(err)
	}
	if want := []any{int64(1), int64(1)}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
