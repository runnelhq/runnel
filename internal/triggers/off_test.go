package triggers

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/model"
)

// With Off, the scheduler lists and reloads the triggers but starts no runs, catches
// nothing up and opens no listener (runnel serve --no-triggers, B1 of the threat model).
func TestSchedulerOff(t *testing.T) {
	defer func(d time.Duration) { PollInterval = d }(PollInterval)
	PollInterval = 10 * time.Millisecond
	dir, f, s, _ := setup(t, map[string]string{
		"inbox.trigger.yaml":  fileTrigger("inbox", ""),
		"every.trigger.yaml":  intervalTrigger("every", "1s", ""),
		"hourly.trigger.yaml": cronTrigger("hourly", "0 * * * *", "  catchUp: latest\n"),
		"open.trigger.yaml":   httpTrigger("open", "GET", "/open", "") + "  auth: none\n",
	})
	write(t, dir, "workflows/api.workflow.yaml", apiTarget)
	write(t, dir, "inbox/a.csv", "x\n")
	lastRuns := 0
	s.opts.Off, s.opts.Now, s.opts.Listen = true, time.Now, "0.0.0.0:0"
	s.opts.LastRun = func(*model.Trigger) (time.Time, error) { lastRuns++; return time.Now().Add(-48 * time.Hour), nil }

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	// A new trigger file is picked up while it runs.
	write(t, dir, "triggers/later.trigger.yaml", intervalTrigger("later", "1s", ""))
	for deadline := time.Now().Add(5 * time.Second); len(s.List()) < 5; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("not reloaded: %+v", s.List())
		}
	}
	time.Sleep(1200 * time.Millisecond) // longer than the interval
	cancel()
	<-done

	if f.count() != 0 || lastRuns != 0 || s.HTTPAddress() != "" || !s.Off() {
		t.Errorf("%d runs, %d catch-up lookups, listener %q", f.count(), lastRuns, s.HTTPAddress())
	}
	for _, info := range s.List() {
		if !info.Next.IsZero() || info.Last != nil || !info.Enabled {
			t.Errorf("trigger %+v", info)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.ContainsFunc(f.logs, func(l string) bool { return strings.Contains(l, "triggers: off, 5 loaded, none started") }) ||
		slices.ContainsFunc(f.logs, func(l string) bool { return strings.Contains(l, "auth: none on the network") }) {
		t.Errorf("logs %q", f.logs)
	}
}
