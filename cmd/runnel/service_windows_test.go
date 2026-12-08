package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// TestService installs, starts, changes and removes a real Windows service with the
// Service Control Manager, as the manual tests W48, W70 and W76–W78 do (TESTPLAN).
// It needs administrator rights and changes the computer, so it runs only in the CI
// (CI=true, the Windows runners of GitHub are administrators) or with RUNNEL_TEST_SERVICE=1.
func TestService(t *testing.T) {
	needAdminCI(t, "installs a Windows service")
	s := newServiceTest(t, "")

	// W48, S85: a new service, reported as created.
	res := s.install()
	if !res.Created || !res.Changed {
		t.Fatalf("first install: %+v", res)
	}
	s.runnel("service", "start", "--name", s.name)
	h := s.waitHealth(func(h health) bool { return h.Status == "ok" })
	if h.Scheduler.Triggers != 2 || h.Scheduler.Inactive != 0 {
		t.Errorf("health without --environment: %+v", h.Scheduler)
	}
	// W70: runnel health finds the port of the service.
	s.runnel("health", "--service-name", s.name)

	st := s.status()
	if st.State != "running" || st.Account != "LocalSystem" || !samePath(st.Project, s.dir) || st.Options["port"] != strconv.Itoa(s.port) {
		t.Errorf("status: %+v", st)
	}

	// W48: start type, account and recovery as services.msc shows them; after a crash
	// Windows starts the service again.
	s.checkConfig("LocalSystem")
	s.crashAndRecover()

	// W76: without --editor the API of the editor answers 404 editor_off.
	resp, body := s.get("/api/v1/files/project.yaml")
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(body, "editor_off") {
		t.Errorf("editor API without --editor: %d %s", resp.StatusCode, body)
	}

	// W48: the triggers start runs, each one a line in the log of the service.
	s.waitLog("tick.workflow.yaml")

	// W78: installing again with the same options changes nothing and keeps it running.
	if res := s.install(); res.Changed || res.Restarted || len(res.Changes) != 0 || res.State != "running" {
		t.Errorf("install again: %+v", res)
	}

	// W77, W78: another environment restarts the service; triggers of dev become inactive.
	res = s.install("--environment", "prod")
	if !res.Changed || !res.Restarted || !slices.Equal(res.Changes, []string{"options"}) {
		t.Errorf("install with --environment: %+v", res)
	}
	h = s.waitHealth(func(h health) bool { return h.Scheduler.Environment == "prod" })
	if h.Scheduler.Triggers != 2 || h.Scheduler.Inactive != 1 {
		t.Errorf("health with --environment prod: %+v", h.Scheduler)
	}

	// W78: --no-restart changes the settings, the running service keeps the old ones.
	res = s.install("--environment", "prod", "--log-level", "debug", "--no-restart")
	if !res.Changed || res.Restarted {
		t.Errorf("install with --no-restart: %+v", res)
	}
	if st := s.status(); st.State != "running" || st.Options["log-level"] != "debug" || st.Options["environment"] != "prod" {
		t.Errorf("status after --no-restart: %+v", st)
	}

	// W48: start and stop are in the Event Viewer under the name of the service.
	events := s.program("wevtutil", "qe", "Application", "/q:*[System[Provider[@Name='"+s.name+"']]]", "/c:20", "/f:text")
	if !strings.Contains(events, s.name) {
		t.Errorf("no events of the service in the application log:\n%s", events)
	}

	s.runnel("service", "stop", "--name", s.name)
	if st := s.status(); st.State != "stopped" {
		t.Errorf("state after stop: %q", st.State)
	}
	s.runnel("service", "uninstall", "--name", s.name)
	if out, code := s.try("service", "status", "--name", s.name); code == 0 || !strings.Contains(out, "not installed") {
		t.Errorf("status after uninstall: exit code %d, %s", code, out)
	}
}

type serviceTest struct {
	t    *testing.T
	exe  string
	dir  string
	name string
	port int
}

// installResult and serviceStatus are the parts of the JSON of "runnel service install"
// and "runnel service status" that the test checks.
type installResult struct {
	Created, Changed, Restarted bool
	Changes                     []string
	State                       string
}

type serviceStatus struct {
	State, Account, Project string
	Options                 map[string]string
}

type health struct {
	Status    string
	Version   string
	Scheduler struct {
		Environment                string
		Triggers, Active, Inactive int
	}
}

// needAdminCI skips tests that change the computer (services, scheduled tasks) unless
// they run in the CI (CI=true, the Windows runners of GitHub are administrators) or with
// RUNNEL_TEST_SERVICE=1, and always without administrator rights or with -short.
func needAdminCI(t *testing.T, what string) {
	t.Helper()
	if os.Getenv("CI") != "true" && os.Getenv("RUNNEL_TEST_SERVICE") != "1" {
		t.Skip(what + "; runs in the CI or with RUNNEL_TEST_SERVICE=1")
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("needs administrator rights")
	}
	if testing.Short() {
		t.Skip("builds runnel.exe")
	}
}

// buildRunnel builds runnel.exe into a temporary folder.
func buildRunnel(t *testing.T) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "runnel.exe")
	if out, err := exec.Command("go", "build", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatalf("build runnel.exe: %v\n%s", err, out)
	}
	return exe
}

// newServiceTest prepares a service named runnel-test-<pid><suffix> for a project with
// two triggers; the cleanup removes it.
func newServiceTest(t *testing.T, suffix string) *serviceTest {
	t.Helper()
	exe := buildRunnel(t)
	s := &serviceTest{t: t, exe: exe, dir: t.TempDir(), name: fmt.Sprintf("runnel-test-%d%s", os.Getpid(), suffix), port: freePort(t)}
	writeServiceProject(t, s.dir)
	t.Cleanup(func() {
		// Leave nothing behind, also when the test failed half way.
		_ = exec.Command(exe, "service", "stop", "--name", s.name).Run()
		_ = exec.Command(exe, "service", "uninstall", "--name", s.name).Run()
	})
	return s
}

// writeServiceProject writes a project with two triggers every second: one for the
// environment dev, one for every environment.
func writeServiceProject(t *testing.T, dir string) {
	t.Helper()
	files := map[string]string{
		"project.yaml":                       "kind: Project\napiVersion: runnel/v1\nname: service-test\ndefaultEnvironment: dev\n",
		"environments/dev.environment.yaml":  "kind: Environment\napiVersion: runnel/v1\n",
		"environments/prod.environment.yaml": "kind: Environment\napiVersion: runnel/v1\n",
		"workflows/tick.workflow.yaml": "kind: Workflow\napiVersion: runnel/v1\nactions:\n" +
			"  - { id: start, type: core.start }\n  - { id: log, type: core.log, with: { message: tick } }\n" +
			"links:\n  - { from: start, to: log }\n",
		"triggers/tick.trigger.yaml": "kind: Trigger\napiVersion: runnel/v1\ntype: interval\n" +
			"workflow: tick\nwith:\n  every: 1s\n",
		"triggers/tick-dev.trigger.yaml": "kind: Trigger\napiVersion: runnel/v1\ntype: interval\n" +
			"workflow: tick\nenvironment: dev\nwith:\n  every: 1s\n",
	}
	writeFiles(t, dir, files)
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

// install runs "runnel service install --json" with the options of the test and extra.
func (s *serviceTest) install(extra ...string) installResult {
	s.t.Helper()
	args := append([]string{"service", "install", "--json", "--name", s.name, "--account", "LocalSystem",
		"--start", "manual", "--port", strconv.Itoa(s.port)}, extra...)
	var res installResult
	s.decode(s.runnel(append(args, s.dir)...), &res)
	return res
}

func (s *serviceTest) status() serviceStatus {
	s.t.Helper()
	var st serviceStatus
	s.decode(s.runnel("service", "status", "--json", "--name", s.name), &st)
	return st
}

func (s *serviceTest) decode(out string, v any) {
	s.t.Helper()
	if err := json.Unmarshal([]byte(out), v); err != nil {
		s.t.Fatalf("decode %q: %v", out, err)
	}
}

// runnel runs runnel.exe and fails the test unless it exits with 0; it returns stdout.
func (s *serviceTest) runnel(args ...string) string {
	s.t.Helper()
	cmd := exec.Command(s.exe, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		s.t.Fatalf("runnel %s: %v\n%s%s", strings.Join(args, " "), err, stdout.String(), stderr.String())
	}
	return stdout.String()
}

// try runs runnel.exe and returns its output and exit code.
func (s *serviceTest) try(args ...string) (string, int) {
	out, err := exec.Command(s.exe, args...).CombinedOutput()
	if err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			return string(out), exitErr.ExitCode()
		}
		s.t.Fatalf("runnel %s: %v", strings.Join(args, " "), err)
	}
	return string(out), 0
}

// program runs another program of Windows and returns its output.
func (s *serviceTest) program(name string, args ...string) string {
	s.t.Helper()
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		s.t.Fatalf("%s: %v\n%s", name, err, out)
	}
	return string(out)
}

func (s *serviceTest) get(path string) (*http.Response, string) {
	s.t.Helper()
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d%s", s.port, path))
	if err != nil {
		s.t.Fatalf("GET %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

// waitHealth asks the service for its health until ok returns true (after a start or
// restart the server needs a moment).
func (s *serviceTest) waitHealth(ok func(health) bool) health {
	s.t.Helper()
	var last string
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/v1/health", s.port))
		if err != nil {
			last = err.Error()
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		last = string(body)
		var h health
		if json.Unmarshal(body, &h) == nil && ok(h) {
			return h
		}
	}
	s.t.Fatalf("health of the service not as expected after a minute: %s", last)
	return health{}
}

// waitLog waits until the log file of the service contains text.
func (s *serviceTest) waitLog(text string) {
	s.t.Helper()
	file := filepath.Join(os.Getenv("ProgramData"), "runnel", "logs", s.name+".log")
	var last []byte
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		last, _ = os.ReadFile(file)
		if bytes.Contains(last, []byte(text)) {
			return
		}
	}
	s.t.Fatalf("log %s lacks %q after a minute:\n%s", file, text, last)
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
