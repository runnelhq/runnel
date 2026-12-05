package main

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestServicePrograms covers the parts of W58, W59 and W73 that need a real service:
// shell.run and shell.powershell run with the account of the service, and a secret of
// the store of the service (runnel secret set --service, DPAPI of the computer) reaches
// the run but shows only as *** in the run and the log.
func TestServicePrograms(t *testing.T) {
	needAdminCI(t, "installs a Windows service")
	s := newServiceTest(t, "-programs")
	writeFiles(t, s.dir, map[string]string{
		"workflows/who.workflow.yaml": `kind: Workflow
apiVersion: runnel/v1
name: who
actions:
  - id: start
    type: core.start
  - id: whoami
    type: shell.run
    with: { program: whoami, timeout: 1m }
  - id: ps
    type: shell.powershell
    with:
      edition: windows
      script: |
        "user=" + [Environment]::UserName
        "token=" + $env:TOKEN
      env:
        TOKEN: "${secret:api-token}"
      timeout: 1m
  - id: report
    type: core.log
    with:
      message: "{{ trim(results.whoami.output.stdout) }} {{ results.ps.output.stdout }}"
links:
  - { from: start, to: whoami }
  - { from: whoami, to: ps }
  - { from: ps, to: report }
`,
	})
	secrets := filepath.Join(os.Getenv("ProgramData"), "runnel", "secrets")
	before := folderEntries(secrets)
	logFile := s.logFile()
	t.Cleanup(func() {
		_ = exec.Command(s.exe, "service", "stop", "--name", s.name).Run()
		_ = exec.Command(s.exe, "service", "uninstall", "--name", s.name).Run()
		_ = exec.Command(s.exe, "secret", "delete", "api-token", s.dir, "--service").Run()
		for name := range folderEntries(secrets) {
			if !before[name] {
				_ = os.RemoveAll(filepath.Join(secrets, name))
			}
		}
		_ = os.Remove(logFile)
	})

	s.install("--editor")

	// W73: the secret goes into the store of the service, the value over stdin.
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	value := "rn-" + hex.EncodeToString(b)
	s.runnelInput(value+"\n", "secret", "set", "api-token", s.dir, "--service")
	if out := s.runnel("secret", "list", s.dir, "--service"); !strings.Contains(out, "api-token") {
		t.Errorf("secret list --service:\n%s", out)
	}
	s.runnel("secret", "missing", s.dir, "--service")
	// Only Administrators and SYSTEM may use the folder (the account LocalSystem adds no
	// entry); it inherits nothing from %ProgramData%.
	if got := folderTrustees(t, secrets); got != "S-1-5-18 S-1-5-32-544" {
		t.Errorf("trustees of the secrets folder: %s", got)
	}

	s.runnel("service", "start", "--name", s.name)
	s.waitHealth(func(h health) bool { return h.Status == "ok" })

	// W58, W59: both programs run with the account of the service; the secret is masked.
	id := s.startRun("workflows/who.workflow.yaml")
	s.waitRun(id, time.Minute, func(r runInfo) bool { return r.Status != "running" })
	r := s.run(id)
	log := r.logText()
	lower := strings.ToLower(log)
	if r.Status != "succeeded" || !strings.Contains(lower, `nt authority\system`) ||
		!strings.Contains(lower, "user=system") || !strings.Contains(log, "token=***") {
		t.Errorf("run in the service: %+v\n%s", r, log)
	}
	if strings.Contains(log, value) {
		t.Error("the secret is in the log of the run")
	}
	s.runnel("service", "stop", "--name", s.name)
	if data, err := os.ReadFile(logFile); err != nil || strings.Contains(string(data), value) {
		t.Errorf("log of the service: %v (or it contains the secret)", err)
	}
}

// runnelInput runs runnel.exe with input on stdin and fails the test unless it exits with 0.
func (s *serviceTest) runnelInput(input string, args ...string) string {
	s.t.Helper()
	cmd := exec.Command(s.exe, args...)
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	if err != nil {
		s.t.Fatalf("runnel %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}
