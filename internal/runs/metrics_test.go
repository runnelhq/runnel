package runs

import (
	"sync"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/engine/workflow"
)

func TestMetrics(t *testing.T) {
	var m Metrics
	m.Add(workflow.Succeeded, "", 50*time.Millisecond)
	m.Add(workflow.Succeeded, "cron:nightly", 2*time.Second)
	m.Add(workflow.Failed, "http:import", 10*time.Second) // on the bound: counts in it
	m.Add(workflow.Failed, TriggerError, 3*time.Hour)     // above all bounds
	m.Add(workflow.Cancelled, "file:inbox", time.Minute)
	m.Add(workflow.Skipped, "run:after", -time.Second) // unknown status and trigger, negative time
	m.Add(workflow.Succeeded, "interval:often", time.Millisecond)
	m.Add(workflow.Succeeded, "after:report", time.Millisecond)
	m.Add(workflow.Cancelled, "mail:invoices", time.Minute)

	s := m.Snapshot()
	want := map[[2]int]uint64{{0, 0}: 1, {0, 1}: 1, {0, 2}: 1, {1, 4}: 1, {1, 7}: 1, {2, 3}: 1, {1, 8}: 1, {0, 5}: 1, {2, 6}: 1}
	for si := range MetricStatuses {
		for ti := range MetricTriggers {
			if got := s.Runs[si][ti]; got != want[[2]int{si, ti}] {
				t.Errorf("runs %s/%s = %d, want %d", MetricStatuses[si], MetricTriggers[ti], got, want[[2]int{si, ti}])
			}
		}
	}
	if s.Count != [3]uint64{4, 3, 2} {
		t.Errorf("count %v", s.Count)
	}
	// succeeded: 1 ms, 1 ms and 50 ms ≤ 0.1 s, 2 s ≤ 5 s.
	if b := s.Buckets[0]; b[0] != 3 || b[1] != 3 || b[2] != 3 || b[3] != 4 || b[len(b)-1] != 4 {
		t.Errorf("succeeded buckets %v", b)
	}
	// failed: -1 s ≤ 0.1 s, 10 s ≤ 10 s, 3 h above 7200 s.
	if b := s.Buckets[1]; b[0] != 1 || b[3] != 1 || b[4] != 2 || b[len(b)-1] != 2 {
		t.Errorf("failed buckets %v", b)
	}
	if s.Sum[0] != 2.052 || s.Sum[1] != 10+3*3600 || s.Sum[2] != 120 {
		t.Errorf("sum %v", s.Sum)
	}
}

func TestMetricsConcurrent(t *testing.T) {
	var m Metrics
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 1000 {
				m.Add(workflow.Succeeded, "cron:x", time.Second)
			}
		})
	}
	wg.Wait()
	if s := m.Snapshot(); s.Runs[0][1] != 8000 || s.Count[0] != 8000 || s.Sum[0] != 8000 {
		t.Errorf("%+v", s)
	}
}

// BenchmarkMetricsAdd measures the counting at the end of a run.
//
//	go test ./internal/runs -run XXX -bench MetricsAdd -benchmem
func BenchmarkMetricsAdd(b *testing.B) {
	var m Metrics
	b.ReportAllocs()
	for b.Loop() {
		m.Add(workflow.Succeeded, "http:import", 1500*time.Millisecond)
	}
}

// The arrays have one place for each trigger type.
func TestMetricTriggers(t *testing.T) {
	if n := len(MetricsSnapshot{}.Runs[0]); n != len(MetricTriggers) {
		t.Errorf("%d places for %d triggers", n, len(MetricTriggers))
	}
}
