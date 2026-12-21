package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/mgr"
)

// TestServiceHistoryAndLog covers the parts of W65, W66 and W70 that need a real service:
// the run history survives a restart and a crash, its folder is protected, the log in
// JSON and back in text, and runnel health reports a broken trigger.
func TestServiceHistoryAndLog(t *testing.T) {
	needAdminCI(t, "installs a Windows service")
	s := newServiceTest(t, "-history")
	writeFiles(t, s.dir, map[string]string{
		"workflows/long.workflow.yaml": "kind: Workflow\napiVersion: runnel/v1\nactions:\n" +
			"  - { id: start, type: core.start }\n  - { id: wait, type: core.wait, with: { duration: 5m } }\n" +
			"links:\n  - { from: start, to: wait }\n",
	})
	// The default folder of the history: only it is protected (an own --history-dir may be
	// shared with runnel serve, ADR 0026). The test removes what it adds there.
	hist := filepath.Join(os.Getenv("ProgramData"), "runnel", "history")
	before := folderEntries(hist)
	logFile := s.logFile()
	t.Cleanup(func() {
		_ = exec.Command(s.exe, "service", "stop", "--name", s.name).Run()
		_ = exec.Command(s.exe, "service", "uninstall", "--name", s.name).Run()
		for name := range folderEntries(hist) {
			if !before[name] {
				_ = os.RemoveAll(filepath.Join(hist, name))
			}
		}
		_ = os.Remove(logFile)
		for i := 1; i <= 5; i++ {
			_ = os.Remove(logFile + "." + strconv.Itoa(i))
		}
	})
	base := []string{"--editor"}

	// W65, W66: with the editor and the log in JSON.
	out := s.runnel(append(s.installArgs(base...), "--log-format", "json", "--log-level", "debug", s.dir)...)
	if !strings.Contains(out, "run history in "+hist) {
		t.Errorf("install names no history folder:\n%s", out)
	}
	s.runnel("service", "start", "--name", s.name)
	s.waitHealth(func(h health) bool { return h.Status == "ok" })

	// W65: a run from the editor is in the history after stop and start.
	id := s.startRun("workflows/tick.workflow.yaml")
	s.waitRun(id, time.Minute, func(r runInfo) bool { return r.Status == "succeeded" })
	s.runnel("service", "stop", "--name", s.name)
	s.runnel("service", "start", "--name", s.name)
	s.waitHealth(func(h health) bool { return h.Status == "ok" })
	if r := s.run(id); r.Status != "succeeded" || !strings.Contains(r.logText(), "tick") {
		t.Errorf("run from before the restart: %+v", r)
	}

	// W65: only the account of the service (here LocalSystem), Administrators and SYSTEM
	// may use the history folder; it inherits nothing from its parent.
	if got := folderTrustees(t, hist); got != "S-1-5-18 S-1-5-32-544" {
		t.Errorf("trustees of the history folder: %s", got)
	}

	// W65: a run that is running when the process ends is failed after the restart (the
	// recovery of the service starts it again after 10 seconds), once it has had no sign
	// of life for 2 minutes (history.StaleAfter).
	long := s.startRun("workflows/long.workflow.yaml")
	s.waitRun(long, time.Minute, func(r runInfo) bool { return r.Status == "running" })
	// The API knows the run before the history has it: it is written in a goroutine of its
	// own (internal/runs/record.go). Killed before, the run would be lost (#795).
	s.waitInHistory(hist, long)
	pid := s.processID()
	s.program("taskkill", "/F", "/PID", strconv.Itoa(int(pid)))
	s.waitHealth(func(h health) bool { return h.Status == "ok" })
	if s.processID() == pid {
		t.Error("the service runs in the killed process")
	}
	s.waitRun(long, 3*time.Minute, func(r runInfo) bool { return r.Status != "running" })
	if r := s.run(long); r.Status != "failed" || !strings.Contains(r.Error, "runnel stopped while the run was running") {
		t.Errorf("run of the killed process: %+v", r)
	}

	// W66: each line of the log is a JSON object; each run that ended has a line with
	// run, path and status.
	data, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	ended := false
	for line := range strings.Lines(string(data)) {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not JSON: %q", line)
		}
		if m["run"] == id && m["path"] == "workflows/tick.workflow.yaml" && m["status"] == "succeeded" {
			ended = true
		}
	}
	if !ended {
		t.Errorf("no line for the run %s in the log:\n%s", id, data)
	}

	// W66: installed again without the options, the log is text again, without DEBUG.
	if res := s.install(base...); !res.Changed || !res.Restarted {
		t.Errorf("install without log options: %+v", res)
	}
	s.waitHealth(func(h health) bool { return h.Status == "ok" })
	s.waitRun(s.startRun("workflows/tick.workflow.yaml"), time.Minute, func(r runInfo) bool { return r.Status == "succeeded" })
	data, err = os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range lastLines(data, 3) {
		if strings.HasPrefix(line, "{") || strings.Contains(line, "DEBUG") {
			t.Errorf("after installing without log options: %q", line)
		}
	}

	// W70: a trigger with a missing workflow makes the service degraded; runnel health
	// exits with 1 and names the file.
	writeFiles(t, s.dir, map[string]string{
		"triggers/tick.trigger.yaml": "kind: Trigger\napiVersion: runnel/v1\ntype: interval\n" +
			"workflow: missing\nwith:\n  every: 1s\n",
	})
	s.waitHealth(func(h health) bool { return h.Status == "degraded" })
	out, code := s.try("health", "--service-name", s.name)
	if code != 1 || !strings.Contains(out, "degraded") || !strings.Contains(out, "tick.trigger.yaml") {
		t.Errorf("health with a broken trigger: exit code %d\n%s", code, out)
	}
}

// runInfo is the part of a run of the API that the tests check.
type runInfo struct {
	ID, Status, Error string
	Log               []struct{ Message string }
}

func (r runInfo) logText() string {
	var b strings.Builder
	for _, l := range r.Log {
		b.WriteString(l.Message + "\n")
	}
	return b.String()
}

// installArgs returns the arguments of "runnel service install" with the options of the
// test and extra, without --json and the project.
func (s *serviceTest) installArgs(extra ...string) []string {
	return append([]string{"service", "install", "--name", s.name, "--account", "LocalSystem",
		"--start", "manual", "--port", strconv.Itoa(s.port)}, extra...)
}

// logFile returns the log file of the service.
func (s *serviceTest) logFile() string {
	return filepath.Join(os.Getenv("ProgramData"), "runnel", "logs", s.name+".log")
}

// startRun starts a run as the editor does and returns its ID.
func (s *serviceTest) startRun(path string) string {
	s.t.Helper()
	body, _ := json.Marshal(map[string]string{"path": path})
	resp, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/api/v1/runs", s.port), "application/json", bytes.NewReader(body))
	if err != nil {
		s.t.Fatalf("start %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	var r runInfo
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil || resp.StatusCode != http.StatusCreated {
		s.t.Fatalf("start %s: %d %v", path, resp.StatusCode, err)
	}
	return r.ID
}

// run returns a run of the API, from memory or the history.
func (s *serviceTest) run(id string) runInfo {
	s.t.Helper()
	resp, body := s.get("/api/v1/runs/" + id)
	var r runInfo
	if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(body), &r) != nil {
		s.t.Fatalf("run %s: %d %s", id, resp.StatusCode, body)
	}
	return r
}

// waitRun asks for a run until ok returns true.
func (s *serviceTest) waitRun(id string, timeout time.Duration, ok func(runInfo) bool) {
	s.t.Helper()
	var r runInfo
	for deadline := time.Now().Add(timeout); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		if r = s.run(id); ok(r) {
			return
		}
	}
	s.t.Fatalf("run %s not as expected after %s: %+v", id, timeout, r)
}

// waitInHistory waits until the history file in hist has the run, as runnel runs reads it.
func (s *serviceTest) waitInHistory(hist, id string) {
	s.t.Helper()
	var out string
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		var code int
		if out, code = s.try("runs", s.dir, id, "--history-dir", hist, "--json"); code == 0 {
			return
		}
	}
	s.t.Fatalf("run %s not in the history after 30s:\n%s", id, out)
}

// folderEntries returns the names in a folder; none if it is missing.
func folderEntries(dir string) map[string]bool {
	entries, _ := os.ReadDir(dir)
	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name()] = true
	}
	return names
}

// processID returns the process of the running service.
func (s *serviceTest) processID() uint32 {
	s.t.Helper()
	m, err := mgr.Connect()
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = m.Disconnect() }()
	svc, err := m.OpenService(s.name)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = svc.Close() }()
	st, err := svc.Query()
	if err != nil || st.ProcessId == 0 {
		s.t.Fatalf("process of the service: %+v %v", st, err)
	}
	return st.ProcessId
}

// folderTrustees returns the SIDs that the permissions of a folder name, sorted and
// separated by spaces; it fails the test if the folder inherits permissions.
func folderTrustees(t *testing.T, dir string) string {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	if control, _, err := sd.Control(); err != nil || control&windows.SE_DACL_PROTECTED == 0 {
		t.Errorf("the permissions of %s are inherited (%v)", dir, err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for i := range uint32(dacl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			t.Fatal(err)
		}
		seen[(*windows.SID)(unsafe.Pointer(&ace.SidStart)).String()] = true
	}
	var sids []string
	for sid := range seen {
		sids = append(sids, sid)
	}
	slices.Sort(sids)
	return strings.Join(sids, " ")
}

// writeFiles writes files below dir with their folders.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// lastLines returns the last n lines of data that are not empty.
func lastLines(data []byte, n int) []string {
	lines := strings.Split(strings.TrimRight(string(data), "\r\n"), "\n")
	return lines[max(0, len(lines)-n):]
}
