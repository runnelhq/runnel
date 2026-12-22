package pipeline

import (
	"context"
	"testing"

	"github.com/runnelhq/runnel/internal/record"
)

// The order of the records is a promise to users (docs/KONZEPT.md, "Reihenfolge"): along
// a path without merged links and without copies, records stay in the order in which they
// were emitted, also behind branches, a filter and distribution: roundRobin.
func TestRunKeepsOrder(t *testing.T) {
	const count = 20000
	for _, batch := range []int{1, 7, 500} {
		res, c, _ := run(context.Background(), t, `
transforms:
  - { id: gen, type: core.generate-rows, with: { count: 20000, numberField: n } }
  - { id: calc, type: core.calculate, with: { fields: [ { name: even, value: "{{ record.n % 2 == 0 }}" } ] } }
  - { id: filter, type: core.filter, with: { condition: "{{ record.even }}", else: odd } }
  - { id: even, type: test.collect }
  - { id: odd, type: test.collect }
  - { id: chain, type: test.collect }
  - { id: share, type: core.dummy, distribution: roundRobin }
  - { id: first, type: test.collect }
  - { id: second, type: test.collect }
links:
  - { from: gen, to: calc }
  - { from: calc, to: filter }
  - { from: filter, to: even }
  - { from: filter, to: odd }
  - { from: calc, to: chain }
  - { from: calc, to: share }
  - { from: share, to: first }
  - { from: share, to: second }
`, func(o *Options) { o.BatchSize, o.BufferSize = batch, 3*batch })
		if res.Status != Succeeded {
			t.Fatalf("%s %v", res.Status, res.Err)
		}
		for id, want := range map[string]int{"chain": count, "even": count / 2, "odd": count / 2, "first": count / 2, "second": count / 2} {
			if len(c.recs[id]) != want {
				t.Errorf("batches of %d: %s got %d records, want %d", batch, id, len(c.recs[id]), want)
			}
			checkOrder(t, batch, id, c.recs[id])
		}
	}
}

func checkOrder(t *testing.T, batch int, id string, recs []record.Record) {
	t.Helper()
	last := int64(0)
	for i, rec := range recs {
		v, _ := rec.Get("n")
		n, _ := v.(int64)
		if n <= last {
			t.Errorf("batches of %d: %s got record %d as number %d, after record %d", batch, id, n, i+1, last)
			return
		}
		last = n
	}
}
