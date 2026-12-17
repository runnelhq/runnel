package cli

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime/pprof"
	"strings"
	"sync"
	"testing"
	"time"
)

// syncBuffer is a bytes.Buffer that can be read while the server writes to it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// notStopped reports that the server did not stop in time, with its output and the
// stacks of all goroutines: the failure is rare (Windows runners) and shows where the
// server hangs only this way.
func notStopped(t *testing.T, msg string, outs ...*syncBuffer) {
	t.Helper()
	var b strings.Builder
	for _, out := range outs {
		b.WriteString(out.String())
	}
	var stacks bytes.Buffer
	_ = pprof.Lookup("goroutine").WriteTo(&stacks, 1)
	t.Errorf("%s; output:\n%s\ngoroutines:\n%s", msg, b.String(), stacks.String())
}

var listenPattern = regexp.MustCompile(`Listening on (http://127\.0\.0\.1:\d+)`)

func TestServe(t *testing.T) {
	chdirRepoRoot(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out, errOut syncBuffer
	done := make(chan int, 1)
	go func() {
		done <- ExecuteContext(ctx, []string{"serve", "--port", "0", "examples/hello/workflows"}, &out, &errOut)
	}()

	var base string
	for deadline := time.Now().Add(10 * time.Second); base == ""; {
		if m := listenPattern.FindStringSubmatch(out.String()); m != nil {
			base = m[1]
		} else if time.Now().After(deadline) {
			t.Fatalf("server did not start; output %q, errors %q", out.String(), errOut.String())
		}
		time.Sleep(10 * time.Millisecond)
	}

	resp, err := http.Get(base + "/api/v1/projects/current")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"name": "hello"`) {
		t.Errorf("status %d, body %s", resp.StatusCode, body)
	}

	cancel()
	select {
	case code := <-done:
		if code != 0 || !strings.Contains(out.String(), "Server stopped") || !strings.Contains(out.String(), "Starting runnel dev (") {
			t.Errorf("exit code %d, output %q", code, out.String())
		}
	case <-time.After(10 * time.Second):
		notStopped(t, "server did not stop after cancel", &out, &errOut)
	}
}

// startServe starts "runnel serve" with args and returns its address and a channel
// with its exit code.
func startServe(ctx context.Context, t *testing.T, out, errOut *syncBuffer, args ...string) (string, chan int) {
	t.Helper()
	done := make(chan int, 1)
	go func() {
		done <- ExecuteContext(ctx, append([]string{"serve", "--port", "0"}, args...), out, errOut)
	}()
	for deadline := time.Now().Add(10 * time.Second); ; {
		if m := listenPattern.FindStringSubmatch(out.String()); m != nil {
			return m[1], done
		} else if time.Now().After(deadline) {
			t.Fatalf("server did not start; output %q, errors %q", out.String(), errOut.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// With --stop-timeout, stopping lets running runs end before it cancels them (S41).
func TestServeStopTimeout(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"project.yaml": "kind: Project\napiVersion: runnel/v1\nname: p\n",
		"workflows/wait.workflow.yaml": "kind: Workflow\napiVersion: runnel/v1\nparameters:\n  - { name: D }\n" +
			"actions:\n  - { id: start, type: core.start }\n  - { id: wait, type: core.wait, with: { duration: \"${D}\" } }\n" +
			"links:\n  - { from: start, to: wait }\n",
	})
	for _, c := range []struct {
		name, delay, want string
	}{
		{"ends in time", "300ms", "waiting up to 5s for 1 running run to end"},
		{"cancelled", "1h", "cancelling 1 run still running after 500ms"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var out, errOut syncBuffer
			timeout := map[string]string{"300ms": "5s", "1h": "500ms"}[c.delay]
			base, done := startServe(ctx, t, &out, &errOut, "--stop-timeout", timeout, dir)
			resp, err := http.Post(base+"/api/v1/runs", "application/json", strings.NewReader(`{"path": "workflows/wait.workflow.yaml", "params": {"D": "`+c.delay+`"}}`))
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusCreated {
				t.Fatalf("start: %d", resp.StatusCode)
			}
			cancel()
			select {
			case code := <-done:
				if code != 0 || !strings.Contains(out.String(), c.want) {
					t.Errorf("exit code %d, output %q", code, out.String())
				}
			case <-time.After(10 * time.Second):
				notStopped(t, "server did not stop", &out, &errOut)
			}
		})
	}
}

// Without a project, serve starts and the editor creates one in the folder (R10).
func TestServeWithoutProject(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir := t.TempDir()
	var out, errOut syncBuffer
	base, done := startServe(ctx, t, &out, &errOut, "--history-dir", t.TempDir(), dir)
	if !strings.Contains(out.String(), "No project in "+dir+"; open the editor to create one") {
		t.Errorf("output %q", out.String())
	}
	get := func(path string) (int, string) {
		resp, err := http.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode, string(body)
	}
	if code, body := get("/api/v1/projects/current"); code != http.StatusConflict || !strings.Contains(body, "no_project") {
		t.Errorf("without project: %d %s", code, body)
	}
	resp, err := http.Post(base+"/api/v1/project", "application/json", strings.NewReader(`{"name": "demo"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d", resp.StatusCode)
	}
	if code, body := get("/api/v1/projects/current"); code != http.StatusOK || !strings.Contains(body, `"name": "demo"`) {
		t.Errorf("after create: %d %s", code, body)
	}
	if !strings.Contains(out.String(), `created project "demo" in `+dir) {
		t.Errorf("output %q", out.String())
	}
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit code %d, output %q", code, out.String())
		}
	case <-time.After(10 * time.Second):
		notStopped(t, "server did not stop", &out, &errOut)
	}
}

func TestServeErrors(t *testing.T) {
	code, _, errOut := run(t, "serve", filepath.Join(t.TempDir(), "missing"))
	if code != 1 || !strings.Contains(errOut, "no project (project.yaml) found, and") || !strings.Contains(errOut, "is not a folder") {
		t.Errorf("missing folder: exit code %d, stderr %q", code, errOut)
	}
	// The Windows service needs a project.
	err := runServer(context.Background(), serveConfig{Dir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "no project (project.yaml) found in") {
		t.Errorf("service without project: %v", err)
	}
	code, _, errOut = run(t, "serve", "--port", "70000", ".")
	if code != 1 || !strings.Contains(errOut, "invalid --port 70000") {
		t.Errorf("invalid port: exit code %d, stderr %q", code, errOut)
	}
	code, _, errOut = run(t, "serve", "--templates-url", "http://mirror.example/", ".")
	if code != 1 || !strings.Contains(errOut, "the template catalog http://mirror.example/ needs https://") {
		t.Errorf("template catalog over http: exit code %d, stderr %q", code, errOut)
	}
	t.Setenv("RUNNEL_TEMPLATES_URL", "ftp://mirror.example/")
	code, _, errOut = run(t, "serve", ".")
	if code != 1 || !strings.Contains(errOut, "invalid address of the template catalog") {
		t.Errorf("RUNNEL_TEMPLATES_URL: exit code %d, stderr %q", code, errOut)
	}
	t.Setenv("RUNNEL_TEMPLATES_URL", "")
	code, _, errOut = run(t, "serve", "--stop-timeout", "-1s", ".")
	if code != 1 || !strings.Contains(errOut, "invalid --stop-timeout -1s") {
		t.Errorf("invalid stop timeout: exit code %d, stderr %q", code, errOut)
	}
	// --environment must name an environment of the project (ADR 0031).
	project := triggerProject(t, nil)
	code, _, errOut = run(t, "serve", "--port", "0", "--history-dir", t.TempDir(), "--environment", "prod", project)
	if code != 1 || !strings.Contains(errOut, `environment "prod" not found: the project has no environments (files *.environment.yaml)`) {
		t.Errorf("unknown environment: exit code %d, stderr %q", code, errOut)
	}
	code, _, errOut = run(t, "serve", "--port", "0", "--environment", "prod", t.TempDir())
	if code != 1 || !strings.Contains(errOut, "--environment prod needs a project, but there is none in") {
		t.Errorf("environment without project: exit code %d, stderr %q", code, errOut)
	}
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
