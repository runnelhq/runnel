package triggers

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/model"
)

// catchUpScheduler is a scheduler at now whose run history has the last run of each
// trigger in last (missing: none).
func catchUpScheduler(t *testing.T, triggers map[string]string, now time.Time, last map[string]time.Time, lastErr error) (*fake, *Scheduler, *[]string, *[]string) {
	t.Helper()
	dir, f, _, _ := setup(t, triggers)
	var asked, warns []string
	s := New(Options{Dir: dir, Start: f.start, Running: f.isRunning, Log: f.log, Warn: func(msg string) { warns = append(warns, msg) },
		Now: func() time.Time { return now },
		LastRun: func(tr *model.Trigger) (time.Time, error) {
			asked = append(asked, tr.Name)
			return last[tr.Name], lastErr
		}})
	s.Reload()
	return f, s, &asked, &warns
}

func at(day, hour, minute int) time.Time {
	return time.Date(2026, 11, day, hour, minute, 0, 0, time.UTC)
}

// Several missed times: one run for the latest; the next regular time follows as usual
// and overlap: skip applies to the run that catches up like to any other.
func TestCatchUpLatest(t *testing.T) {
	now := at(20, 10, 0).Add(30 * time.Second)
	f, s, _, _ := catchUpScheduler(t, map[string]string{
		"hourly.trigger.yaml": cronTrigger("hourly", "0 * * * *", "  catchUp: latest\n"),
	}, now, map[string]time.Time{"hourly": at(20, 6, 0).Add(200 * time.Millisecond)}, nil)
	s.catchUp(now)
	if f.count() != 1 || !f.requests[0].CatchUp.Equal(at(20, 10, 0)) {
		t.Fatalf("runs %d, requests %+v", f.count(), f.requests)
	}
	list := s.List()
	if last := list[0].Last; last == nil || !last.CatchUp.Equal(at(20, 10, 0)) || last.RunID != "run-1" || !list[0].Next.Equal(at(20, 11, 0)) {
		t.Errorf("list %+v", list)
	}
	if !strings.Contains(strings.Join(f.logs, "\n"), `trigger "hourly": started workflows/job.workflow.yaml to catch up 2026-11-20 10:00 UTC, run run-1`) {
		t.Errorf("logs %q", f.logs)
	}
	// 11:00: the run that caught up still runs (overlap: skip).
	s.Tick(at(20, 11, 0))
	if f.count() != 1 || !s.List()[0].Last.Skipped {
		t.Errorf("11:00: %d runs, last %+v", f.count(), s.List()[0].Last)
	}
	// 12:00: a regular run.
	f.running = map[string]bool{}
	s.Tick(at(20, 12, 0))
	if f.count() != 2 || !f.requests[1].CatchUp.IsZero() {
		t.Errorf("12:00: %d runs, %+v", f.count(), f.requests)
	}
}

// overlap: allow starts the regular run while the one that caught up still runs.
func TestCatchUpOverlapAllow(t *testing.T) {
	now := at(20, 10, 30)
	f, s, _, _ := catchUpScheduler(t, map[string]string{
		"hourly.trigger.yaml": cronTrigger("hourly", "0 * * * *", "  catchUp: latest\n  overlap: allow\n"),
	}, now, map[string]time.Time{"hourly": at(20, 8, 0)}, nil)
	s.catchUp(now)
	s.Tick(at(20, 11, 0))
	if f.count() != 2 {
		t.Errorf("runs %d", f.count())
	}
}

func TestCatchUpNothing(t *testing.T) {
	now := at(20, 10, 0)
	for _, c := range []struct {
		name, extra string
		last        time.Time
		want        string // a line of the log
	}{
		// The last run was at the latest time of the schedule.
		{"nothing missed", "  catchUp: latest\n", at(20, 2, 0).Add(time.Second), ""},
		// 02:00 is 8h old.
		{"beyond catchUpWithin", "  catchUp: latest\n  catchUpWithin: 1h\n", at(19, 2, 0), ""},
		// Missed, but catchUp is not set.
		{"catchUp none", "", at(18, 2, 0), ""},
		{"catchUp none given", "  catchUp: none\n", at(18, 2, 0), ""},
		// Never ran, or the server has no history.
		{"no history", "  catchUp: latest\n", time.Time{}, `trigger "daily": no earlier run in the run history, nothing to catch up`},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, s, _, warns := catchUpScheduler(t, map[string]string{"daily.trigger.yaml": cronTrigger("daily", "0 2 * * *", c.extra)}, now,
				map[string]time.Time{"daily": c.last}, nil)
			s.catchUp(now)
			if f.count() != 0 || len(*warns) != 0 {
				t.Errorf("runs %d, warnings %q", f.count(), *warns)
			}
			if c.want != "" && !strings.Contains(strings.Join(f.logs, "\n"), c.want) {
				t.Errorf("logs %q, want %q", f.logs, c.want)
			}
		})
	}
}

// Within catchUpWithin (default 24h): 02:00 is caught up after a day without the server.
func TestCatchUpWithin(t *testing.T) {
	now := at(20, 10, 0)
	f, s, _, _ := catchUpScheduler(t, map[string]string{"daily.trigger.yaml": cronTrigger("daily", "0 2 * * *", "  catchUp: latest\n")}, now,
		map[string]time.Time{"daily": at(17, 2, 0)}, nil)
	s.catchUp(now)
	if f.count() != 1 || !f.requests[0].CatchUp.Equal(at(20, 2, 0)) {
		t.Errorf("runs %d, %+v", f.count(), f.requests)
	}
}

// history: none and errors do not keep the last run: nothing is caught up, the server
// log says why, and the history is not asked; neither are disabled or non-cron triggers.
func TestCatchUpWithoutHistory(t *testing.T) {
	now := at(20, 10, 0)
	f, s, asked, warns := catchUpScheduler(t, map[string]string{
		"none.trigger.yaml":     cronTrigger("none", "0 2 * * *", "  catchUp: latest\n  history: none\n"),
		"errors.trigger.yaml":   cronTrigger("errors", "0 2 * * *", "  catchUp: latest\n  history: errors\n"),
		"disabled.trigger.yaml": strings.Replace(cronTrigger("disabled", "0 2 * * *", "  catchUp: latest\n"), "with:", "enabled: false\nwith:", 1),
	}, now, map[string]time.Time{"none": at(18, 2, 0), "errors": at(18, 2, 0), "disabled": at(18, 2, 0)}, nil)
	s.catchUp(now)
	if f.count() != 0 || len(*asked) != 0 {
		t.Errorf("runs %d, asked %q", f.count(), *asked)
	}
	want := `trigger "errors": missed times are not caught up, history: errors does not keep every run` + "\n" +
		`trigger "none": missed times are not caught up, history: none does not keep every run`
	if got := strings.Join(*warns, "\n"); got != want {
		t.Errorf("warnings:\n%s\nwant:\n%s", got, want)
	}
}

func TestCatchUpHistoryError(t *testing.T) {
	now := at(20, 10, 0)
	f, s, _, warns := catchUpScheduler(t, map[string]string{"daily.trigger.yaml": cronTrigger("daily", "0 2 * * *", "  catchUp: latest\n")}, now,
		nil, errors.New("database is locked"))
	s.catchUp(now)
	if f.count() != 0 || len(*warns) != 1 || !strings.Contains((*warns)[0], "the run history cannot be read: database is locked") {
		t.Errorf("runs %d, warnings %q", f.count(), *warns)
	}
}

// The time zone of the schedule counts: 02:00 in Berlin is 01:00 UTC in winter.
func TestCatchUpTimezone(t *testing.T) {
	now := at(20, 1, 30)
	src := strings.Replace(cronTrigger("daily", "0 2 * * *", "  catchUp: latest\n"), "timezone: UTC", "timezone: Europe/Berlin", 1)
	f, s, _, _ := catchUpScheduler(t, map[string]string{"daily.trigger.yaml": src}, now, map[string]time.Time{"daily": at(18, 1, 0)}, nil)
	s.catchUp(now)
	if f.count() != 1 || !f.requests[0].CatchUp.Equal(at(20, 1, 0)) || f.requests[0].CatchUp.Location().String() != "Europe/Berlin" {
		t.Errorf("runs %d, %+v", f.count(), f.requests)
	}
}

// validate warns about settings without effect, with their position; the trigger stays
// active in the scheduler.
func TestCheckCatchUp(t *testing.T) {
	for _, c := range []struct{ extra, want string }{
		{"  catchUp: latest\n  history: none\n", "triggers/t.trigger.yaml:8:12: warning: catchUp: latest has no effect with history: none; the run history does not keep every run, so missed times are not caught up"},
		{"  catchUp: latest\n  history: errors\n", "triggers/t.trigger.yaml:8:12: warning: catchUp: latest has no effect with history: errors; the run history does not keep every run, so missed times are not caught up"},
		{"  catchUpWithin: 2h\n", "triggers/t.trigger.yaml:8:18: warning: catchUpWithin is only used with catchUp: latest"},
		{"  catchUp: latest\n  catchUpWithin: 2h\n", ""},
	} {
		dir, _, s, _ := setup(t, map[string]string{"t.trigger.yaml": cronTrigger("t", "0 2 * * *", c.extra)})
		tr, err := model.LoadTrigger(filepath.Join(dir, "triggers", "t.trigger.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		p, _ := model.LoadProject(dir)
		got := CheckTrigger(tr, p, dir, nil, "")
		switch {
		case c.want == "" && len(got) != 0:
			t.Errorf("%q: %v", c.extra, got)
		case c.want != "" && (len(got) != 1 || !strings.HasSuffix(got.Error(), strings.TrimPrefix(c.want, "triggers/t.trigger.yaml")) || got[0].Severity != model.SeverityWarning):
			t.Errorf("%q: got %v, want %s", c.extra, got, c.want)
		}
		if len(s.Problems()) != 0 || len(s.List()) != 1 || s.List()[0].Next.IsZero() {
			t.Errorf("%q: problems %v, list %+v", c.extra, s.Problems(), s.List())
		}
	}
}

// Run catches up once at start, before the regular times.
func TestCatchUpInRun(t *testing.T) {
	now := at(20, 10, 30)
	f, s, _, _ := catchUpScheduler(t, map[string]string{"hourly.trigger.yaml": cronTrigger("hourly", "0 * * * *", "  catchUp: latest\n")}, now,
		map[string]time.Time{"hourly": at(20, 8, 0)}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	for deadline := time.Now().Add(5 * time.Second); f.count() == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("not caught up")
		}
	}
	cancel()
	<-done
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.started) != 1 || !f.requests[0].CatchUp.Equal(at(20, 10, 0)) {
		t.Errorf("requests %+v", f.requests)
	}
}
