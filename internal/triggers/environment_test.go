package triggers

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/model"
)

// envSetup is a project with the environments test and prod and triggers of both,
// loaded by a scheduler of the server environment env (ADR 0031).
func envSetup(t *testing.T, env string) (*fake, *Scheduler, *time.Time) {
	t.Helper()
	dir, f, s, now := setup(t, map[string]string{
		"test-cron.trigger.yaml":  cronTrigger("test-cron", "*/15 * * * *", "  catchUp: latest\n") + "environment: test\n",
		"prod-cron.trigger.yaml":  cronTrigger("prod-cron", "*/15 * * * *", "  catchUp: latest\n") + "environment: prod\n",
		"any-cron.trigger.yaml":   cronTrigger("any-cron", "*/15 * * * *", ""),
		"test-api.trigger.yaml":   httpTrigger("test-api", "GET", "/orders/{ID}", "environment: test\n") + "  auth: none\n",
		"prod-api.trigger.yaml":   httpTrigger("prod-api", "GET", "/orders/{ID}", "environment: prod\n") + "  auth: none\n",
		"test-inbox.trigger.yaml": fileTrigger("test-inbox", "environment: test\n"),
	})
	write(t, dir, "environments/test.environment.yaml", "kind: Environment\napiVersion: runnel/v1\n")
	write(t, dir, "environments/prod.environment.yaml", "kind: Environment\napiVersion: runnel/v1\n")
	write(t, dir, "workflows/api.workflow.yaml", apiTarget)
	write(t, dir, "inbox/a.csv", "x\n")
	s.opts.Environment = env
	s.opts.LastRun = func(*model.Trigger) (time.Time, error) { return now.Add(-48 * time.Hour), nil }
	s.Reload()
	return f, s, now
}

// On a server with an environment, triggers of other environments are loaded but start
// no runs: no time, no catch-up, no folder, no route (ADR 0031).
func TestSchedulerEnvironment(t *testing.T) {
	f, s, now := envSetup(t, "prod")
	if p := s.Problems(); len(p) != 0 {
		t.Fatal(p)
	}
	inactive := map[string]string{}
	for _, info := range s.List() {
		if info.Inactive != "" {
			inactive[info.Name] = info.Inactive
			if !info.Next.IsZero() {
				t.Errorf("%s has a next time", info.Name)
			}
		}
	}
	if len(inactive) != 3 || inactive["test-cron"] != "for environment test; this server runs prod" || inactive["test-api"] == "" || inactive["test-inbox"] == "" {
		t.Errorf("inactive %v", inactive)
	}
	s.catchUp(*now)
	pollFiles(s, now)
	pollFiles(s, now)
	*now = time.Date(2026, 11, 20, 10, 15, 0, 0, time.UTC)
	s.Tick(*now)
	// prod-cron catches up (and is still running at 10:15); any-cron runs at 10:15.
	if strings.Join(f.started, ",") != "prod-cron,any-cron" || f.requests[0].CatchUp.IsZero() {
		t.Errorf("started %v, requests %+v", f.started, f.requests)
	}
	// The route of the trigger for test belongs to prod here.
	w := call{method: "GET", path: "/orders/1"}.do(s)
	if w.Code != http.StatusAccepted || f.started[len(f.started)-1] != "prod-api" {
		t.Errorf("%d %s, started %v", w.Code, w.Body, f.started)
	}
	if !slices.ContainsFunc(f.logs, func(l string) bool {
		return strings.Contains(l, "triggers: 3 active, 0 disabled, 0 with problems, 3 for other environments (this server runs prod)")
	}) {
		t.Errorf("logs %q", f.logs)
	}
}

// Without --environment, two http triggers of different environments with the same
// route would both be active: the later one is left out with a hint.
func TestSchedulerEnvironmentRouteConflict(t *testing.T) {
	_, s, _ := envSetup(t, "")
	p := s.Problems()
	if len(p) != 1 || !strings.Contains(p[0].Error(), `route GET /orders/{ID} overlaps trigger "prod-api" of environment prod; start the server with --environment`) {
		t.Fatalf("problems %v", p)
	}
	for _, info := range s.List() {
		if info.Inactive != "" || info.Name == "test-api" {
			t.Errorf("trigger %+v", info)
		}
	}
	// With an environment, both load: one of them is active.
	_, s, _ = envSetup(t, "test")
	if p := s.Problems(); len(p) != 0 {
		t.Fatal(p)
	}
	if w := (call{method: "GET", path: "/orders/1"}).do(s); w.Code != http.StatusAccepted {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

func TestInactiveReason(t *testing.T) {
	tr := &model.Trigger{Environment: "test"}
	for env, want := range map[string]string{"": "", "test": "", "prod": "for environment test; this server runs prod"} {
		if got := InactiveReason(tr, env); got != want {
			t.Errorf("%q: %q", env, got)
		}
	}
	if got := InactiveReason(&model.Trigger{}, "prod"); got != "" {
		t.Errorf("without environment: %q", got)
	}
}
