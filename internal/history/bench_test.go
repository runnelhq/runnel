package history

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// BenchmarkFind lists runs of a history with 20,000 runs, as GET /runs does.
func BenchmarkFind(b *testing.B) {
	ctx := context.Background()
	s, err := Open(ctx, b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	err = s.Update(ctx, func(tx *Tx) error {
		for i := range 20_000 {
			r := Run{ID: fmt.Sprintf("%08d", i), Path: "workflows/a.workflow.yaml", Kind: "workflow", Trigger: "cron:nightly",
				Status: "succeeded", Started: time.Now(), Data: []byte(`{"status":"succeeded"}`)}
			if i < 10 {
				r.Trigger, r.Parent = "http:rare", "parent"
			}
			if err := tx.PutRun(ctx, r); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		b.Fatal(err)
	}
	for _, c := range []struct {
		name string
		f    Filter
	}{
		{"newest", Filter{Limit: 50}},
		{"trigger", Filter{Trigger: "http:rare", Limit: 50}},
		{"parent", Filter{Parent: "parent", Limit: 50}},
	} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := s.Find(ctx, c.f); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
