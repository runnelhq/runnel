package server

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/runs"
	"github.com/runnelhq/runnel/internal/secretstore"
)

const localSecretWorkflow = `kind: Workflow
apiVersion: runnel/v1
name: local
outputs:
  - { name: LENGTH, value: "{{ results.read.output.length }}" }
actions:
  - { id: start, type: core.start }
  - id: read
    type: core.script
    with:
      params: { pw: "${secret:local/app-pw}" }
      script: "return { length: params.pw.length };"
links:
  - { from: start, to: read }
`

// The server reads ${secret:local/…} from the store of Options.Secrets (e.g. that of
// the Windows service), for runs and for triggers; not from the store of the user.
func TestSecretSource(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir()) // an empty store of the user
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv(secretstore.MasterKeyEnv, testKeyA)
	dir, _ := newProject(t)
	writeFile(t, filepath.Join(dir, "workflows", "local.workflow.yaml"), localSecretWorkflow)
	writeFile(t, filepath.Join(dir, "triggers", "hook.yaml"), "kind: Trigger\napiVersion: runnel/v1\nname: hook\ntype: http\n"+
		"target: workflows/local.workflow.yaml\nwith:\n  method: POST\n  path: /hook\n  auth: { token: \"${secret:local/hook-token}\" }\n")
	store := &secretstore.Store{Dir: t.TempDir(), Machine: true}
	for name, value := range map[string]string{"app-pw": "Inj3cted-Pa55", "hook-token": "t0ken-inj3cted"} {
		if err := store.Set(dir, name, value, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	open := func(src secretstore.Source) *Server {
		s, err := New(Options{Dir: dir, Registry: actions.Builtin(), UI: fstest.MapFS{}, Secrets: src})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = s.Shutdown(context.Background())
			_ = s.Close()
		})
		return s
	}

	s := open(secretstore.Fixed(store))
	run := startRun(t, s, `{"path": "workflows/local.workflow.yaml"}`)
	d := waitRun(t, s, run.ID, func(d runs.Detail) bool { return d.Status != runs.StatusRunning })
	if d.Status != "succeeded" || fmt.Sprint(d.Outputs["LENGTH"]) != "13" {
		t.Errorf("run %+v", d.Run)
	}
	s.triggers.Reload()
	if problems := s.triggers.Problems(); len(problems) != 0 {
		t.Errorf("trigger: %v", problems)
	}

	// Without Options.Secrets: the store of the user, which has neither secret.
	s = open(nil)
	rec := do(t, s, "POST", "/api/v1/runs", `{"path": "workflows/local.workflow.yaml"}`)
	if rec.Code == http.StatusCreated || !strings.Contains(rec.Body.String(), `is not set in the local secret store`) {
		t.Errorf("user store: %d %s", rec.Code, rec.Body)
	}
	s.triggers.Reload()
	if problems := s.triggers.Problems(); !strings.Contains(problems.Error(), `secret "hook-token" is not set in the local secret store`) {
		t.Errorf("trigger with the user store: %v", problems)
	}
}
