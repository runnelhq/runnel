package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestScheduledTask (W14): the Windows Task Scheduler starts runnel.exe run as
// SYSTEM; the task shows the exit code of the run as its last result, 0 for a
// workflow that succeeds and 1 for one that fails.
func TestScheduledTask(t *testing.T) {
	needAdminCI(t, "creates a scheduled task")
	exe := buildRunnel(t)
	dir := t.TempDir()
	for name, action := range map[string]string{
		"ok":   "{ id: log, type: core.log, with: { message: scheduled } }",
		"fail": "{ id: log, type: core.abort, with: { message: scheduled } }",
	} {
		content := "kind: Workflow\napiVersion: runnel/v1\nname: " + name + "\nactions:\n" +
			"  - { id: start, type: core.start }\n  - " + action + "\nlinks:\n  - { from: start, to: log }\n"
		if err := os.WriteFile(filepath.Join(dir, name+".workflow.yaml"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct{ workflow, want string }{{"ok", "0"}, {"fail", "1"}} {
		t.Run(tt.workflow, func(t *testing.T) {
			task := fmt.Sprintf("runnel-test-%d-%s", os.Getpid(), tt.workflow)
			command := fmt.Sprintf(`"%s" run --history none "%s"`, exe, filepath.Join(dir, tt.workflow+".workflow.yaml"))
			schtasks(t, "/create", "/tn", task, "/tr", command, "/sc", "once", "/st", "23:59", "/ru", "SYSTEM", "/f")
			t.Cleanup(func() { _ = exec.Command("schtasks", "/delete", "/tn", task, "/f").Run() })
			schtasks(t, "/run", "/tn", task)
			if got := lastResult(t, task); got != tt.want {
				t.Errorf("last result %s, want %s", got, tt.want)
			}
		})
	}
}

func schtasks(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("schtasks", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("schtasks %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// lastResult waits until the task has run and returns its last result. The list
// format, because the CSV of schtasks does not escape the quotes of the command.
func lastResult(t *testing.T, task string) string {
	t.Helper()
	var out string
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		out = schtasks(t, "/query", "/tn", task, "/v", "/fo", "list")
		fields := map[string]string{}
		for line := range strings.Lines(out) {
			if name, value, ok := strings.Cut(line, ":"); ok {
				fields[strings.TrimSpace(name)] = strings.TrimSpace(value)
			}
		}
		// 267011 (0x41303): the task has not run yet; 267009 (0x41301): it is running.
		if r := fields["Last Result"]; r != "" && r != "267011" && r != "267009" && fields["Status"] != "Running" {
			return r
		}
	}
	t.Fatalf("task %s did not finish within a minute:\n%s", task, out)
	return ""
}
