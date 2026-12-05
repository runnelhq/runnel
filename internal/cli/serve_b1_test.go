package cli

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/server"
	"github.com/runnelhq/runnel/internal/server/health"
)

// b1Project is a project with a file trigger, a file waiting for it, and an http trigger
// (B1 of the threat model).
func b1Project(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"project.yaml":                "kind: Project\napiVersion: runnel/v1\nname: p\n",
		"workflows/job.workflow.yaml": "kind: Workflow\napiVersion: runnel/v1\nname: job\nparameters:\n  - { name: FILE }\nactions:\n  - { id: start, type: core.start }\n",
		"triggers/inbox.yaml": "kind: Trigger\napiVersion: runnel/v1\nname: inbox\ntype: file\ntarget: workflows/job.workflow.yaml\n" +
			"with:\n  folder: inbox\n  pattern: \"*.csv\"\n  param: FILE\n",
		"triggers/hook.yaml": "kind: Trigger\napiVersion: runnel/v1\nname: hook\ntype: http\ntarget: workflows/job.workflow.yaml\n" +
			"with:\n  method: POST\n  path: /hook\n  auth: none\n",
		"inbox/a.csv": "x\n",
	})
	return dir
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode, string(body)
}

// With --no-triggers, serve lists the triggers but starts no runs and opens no
// listener, so that a project can be edited while the Windows service runs it.
func TestServeNoTriggers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out, errOut syncBuffer
	base, done := startServe(ctx, t, &out, &errOut, "--no-triggers", "--triggers", "127.0.0.1:0", "--history-dir", t.TempDir(), b1Project(t))
	// serve prints the line after "Listening on …", which startServe waits for.
	const off = "Triggers are off (--no-triggers): they start no runs here"
	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(out.String(), off) && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(out.String(), off) {
		t.Errorf("output %q", out.String())
	}
	// That no runs start is tested in internal/triggers (TestSchedulerOff).
	var list struct {
		Triggers []struct {
			Name string    `json:"name"`
			Next time.Time `json:"next"`
		} `json:"triggers"`
		HTTP string `json:"http"`
		Off  bool   `json:"off"`
	}
	// The scheduler loads the triggers shortly after the start.
	code, body := get(t, base+"/api/v1/triggers")
	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(body, `"hook"`) && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		code, body = get(t, base+"/api/v1/triggers")
	}
	if err := json.Unmarshal([]byte(body), &list); err != nil || code != http.StatusOK || len(list.Triggers) != 2 || list.HTTP != "" || !list.Off ||
		!list.Triggers[0].Next.IsZero() || !list.Triggers[1].Next.IsZero() {
		t.Errorf("triggers: %d %s", code, body)
	}
	var h health.Report
	code, body = get(t, base+"/api/v1/health")
	if err := json.Unmarshal([]byte(body), &h); err != nil || code != http.StatusOK || h.Status != health.OK || !h.Scheduler.Off ||
		h.Listener != nil || !strings.Contains(body, "off (--no-triggers), 2 triggers loaded, none started") {
		t.Errorf("health: %d %s", code, body)
	}
	cancel()
	if code := <-done; code != 0 {
		t.Errorf("exit code %d", code)
	}
}

// The Windows service without --editor serves version, health and metrics only; the
// editor and its API answer 404, other hosts still 403 (B1 of the threat model).
func TestServerWithoutEditor(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out syncBuffer
	done := make(chan error, 1)
	go func() {
		done <- runServer(ctx, serveConfig{Dir: b1Project(t), Port: 0, NoEditor: true, NoTriggers: true,
			Log: func(string) {}, Warn: func(string) {}, Print: func(m string) { _, _ = out.Write([]byte(m + "\n")) }})
	}()
	var base string
	for deadline := time.Now().Add(10 * time.Second); base == ""; time.Sleep(10 * time.Millisecond) {
		if m := listenPattern.FindStringSubmatch(out.String()); m != nil {
			base = m[1]
		} else if time.Now().After(deadline) {
			t.Fatalf("server did not start; output %q", out.String())
		}
	}
	if !strings.Contains(out.String(), "for health and metrics only, the editor is off (install with --editor to use it)") {
		t.Errorf("output %q", out.String())
	}
	for _, path := range []string{"/api/v1/health", "/api/v1/version", "/api/v1/metrics", "/metrics"} {
		if code, body := get(t, base+path); code != http.StatusOK {
			t.Errorf("%s: %d %s", path, code, body)
		}
	}
	for _, path := range []string{"/", "/index.html", "/api/v1/projects/current", "/api/v1/files/project.yaml", "/api/v1/secrets", "/api/v1/project"} {
		if code, body := get(t, base+path); code != http.StatusNotFound || !strings.Contains(body, server.CodeEditorOff) ||
			!strings.Contains(body, "install the service with --editor") {
			t.Errorf("%s: %d %s", path, code, body)
		}
	}
	for _, path := range []string{"/api/v1/runs", "/api/v1/project"} {
		resp, err := http.Post(base+path, "application/json", strings.NewReader(`{"path": "workflows/job.workflow.yaml"}`))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("POST %s: %d", path, resp.StatusCode)
		}
	}
	req, _ := http.NewRequest(http.MethodGet, base+"/api/v1/health", nil)
	req.Host = "evil.example"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("foreign host: %d", resp.StatusCode)
	}
	cancel()
	if err := <-done; err != nil {
		t.Error(err)
	}
}
