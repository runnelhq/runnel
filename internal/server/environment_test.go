package server

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/runs"
)

const envTrigger = "kind: Trigger\napiVersion: runnel/v1\nname: %s\ntype: cron\ntarget: workflows/import.workflow.yaml\n%swith: { schedule: \"0 6 * * *\" }\n"

// envServer is the project of newProject with the environments dev and prod, triggers
// for both and one without, served with the environment env (ADR 0031).
func envServer(t *testing.T, env string) (*Server, error) {
	t.Helper()
	dir, _ := newProject(t)
	writeFile(t, filepath.Join(dir, "environments", "prod.yaml"), "kind: Environment\napiVersion: runnel/v1\nname: prod\nvariables:\n  TARGET: prod\n")
	writeFile(t, filepath.Join(dir, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: demo\ndefaultEnvironment: dev\n")
	for name, extra := range map[string]string{"dev": "environment: dev\n", "prod": "environment: prod\n", "any": ""} {
		writeFile(t, filepath.Join(dir, "triggers", name+".yaml"), strings.Replace(strings.Replace(envTrigger, "%s", name, 1), "%s", extra, 1))
	}
	s, err := New(Options{Dir: dir, Registry: actions.Builtin(), UI: fstest.MapFS{}, Environment: env})
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() {
		_ = s.Shutdown(context.Background())
		_ = s.Close()
	})
	s.triggers.Reload()
	return s, nil
}

// A server with an environment uses it for runs without one, shows the triggers of
// other environments as inactive and names it in /triggers, /project and /health.
func TestServerEnvironment(t *testing.T) {
	s, err := envServer(t, "prod")
	if err != nil {
		t.Fatal(err)
	}
	var res triggersResponse
	rec := do(t, s, "GET", "/api/v1/triggers", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	inactive := map[string]string{}
	for _, info := range res.Triggers {
		inactive[info.Name] = info.Inactive
	}
	if res.Environment != "prod" || len(res.Triggers) != 3 || inactive["dev"] != "for environment dev; this server runs prod" || inactive["prod"] != "" || inactive["any"] != "" {
		t.Errorf("%s", rec.Body)
	}
	expect(t, do(t, s, "GET", "/api/v1/projects/current", ""), http.StatusOK, `"defaultEnvironment": "prod"`)
	h := s.health()
	if h.Scheduler.Environment != "prod" || h.Scheduler.Active != 2 || h.Scheduler.Inactive != 1 {
		t.Errorf("scheduler %+v", h.Scheduler)
	}

	// A run without an environment gets that of the server; a chosen one stays.
	run := startRun(t, s, `{"path": "workflows/import.workflow.yaml"}`)
	d := waitRun(t, s, run.ID, func(d runs.Detail) bool { return d.FinishedAt != nil })
	if d.Environment != "prod" || !strings.Contains(logText(d), "Hello prod") {
		t.Errorf("run %+v", d.Run)
	}
	run = startRun(t, s, `{"path": "workflows/import.workflow.yaml", "environment": "dev"}`)
	if d := waitRun(t, s, run.ID, func(d runs.Detail) bool { return d.FinishedAt != nil }); d.Environment != "dev" {
		t.Errorf("run %+v", d.Run)
	}
}

// Without an environment nothing changes: every trigger is active.
func TestServerWithoutEnvironment(t *testing.T) {
	s, err := envServer(t, "")
	if err != nil {
		t.Fatal(err)
	}
	if h := s.health(); h.Scheduler.Environment != "" || h.Scheduler.Active != 3 || h.Scheduler.Inactive != 0 {
		t.Errorf("scheduler %+v", h.Scheduler)
	}
	expect(t, do(t, s, "GET", "/api/v1/projects/current", ""), http.StatusOK, `"defaultEnvironment": "dev"`)
}

// An environment the project does not have stops the server from starting.
func TestServerUnknownEnvironment(t *testing.T) {
	_, err := envServer(t, "stage")
	if err == nil || err.Error() != `environment "stage" not found (available: dev, prod)` {
		t.Errorf("error %v", err)
	}
}
