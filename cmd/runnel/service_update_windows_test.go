package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/mgr"
)

// TestServiceUpdate covers the parts of W62 and W78 that need a real service: installing
// again without a change keeps the process, the update of README "Aktualisieren" (the
// running runnel.exe cannot be replaced but renamed; after the restart the new version
// runs, and the old one comes back the same way) and that another service is never
// changed (--name Spooler).
func TestServiceUpdate(t *testing.T) {
	needAdminCI(t, "installs a Windows service")
	s := newServiceTest(t, "-update")
	oldExe, newExe := buildVersion(t, "v0.0.1-old"), buildVersion(t, "v0.0.2-new")
	folder := t.TempDir()
	target := filepath.Join(folder, "runnel.exe")
	copyFile(t, oldExe, target)
	s.exe = target // the service runs the runnel.exe it was installed with
	logFile := s.logFile()
	t.Cleanup(func() {
		// Before the temporary folders are removed: the service runs a file in folder.
		_ = exec.Command(oldExe, "service", "stop", "--name", s.name).Run()
		_ = exec.Command(oldExe, "service", "uninstall", "--name", s.name).Run()
		_ = os.Remove(logFile)
	})

	s.install()
	s.runnel("service", "start", "--name", s.name)
	s.waitHealth(func(h health) bool { return h.Status == "ok" && h.Version == "v0.0.1-old" })

	// W78: installing again without a change keeps the process running.
	pid := s.processID()
	if res := s.install(); res.Changed || res.Restarted {
		t.Errorf("install again: %+v", res)
	}
	if got := s.processID(); got != pid {
		t.Errorf("process %d after installing again, before %d", got, pid)
	}

	// W62: the new version checks the project while the old one runs.
	if out, err := exec.Command(newExe, "validate", s.dir).CombinedOutput(); err != nil {
		t.Errorf("validate with the new version: %v\n%s", err, out)
	}
	// The running file cannot be replaced, but renamed.
	if err := os.WriteFile(target, []byte("new"), 0o755); err == nil {
		t.Fatal("replaced the runnel.exe of the running service")
	}
	renameFile(t, target, filepath.Join(folder, "runnel-old.exe"))
	copyFile(t, newExe, target)
	s.runnel("service", "stop", "--name", s.name)
	s.runnel("service", "start", "--name", s.name)
	s.waitHealth(func(h health) bool { return h.Status == "ok" && h.Version == "v0.0.2-new" })
	if st := s.status(); st.State != "running" {
		t.Errorf("state after the update: %+v", st)
	}
	s.waitLog("Starting runnel v0.0.2-new")

	// W62: the way back as in README: stop, old file back, start.
	s.runnel("service", "stop", "--name", s.name)
	renameFile(t, target, filepath.Join(folder, "runnel-new.exe"))
	renameFile(t, filepath.Join(folder, "runnel-old.exe"), target)
	s.runnel("service", "start", "--name", s.name)
	s.waitHealth(func(h health) bool { return h.Status == "ok" && h.Version == "v0.0.1-old" })

	// W78: a service that does not run runnel stays as it is. Only in the CI: a mistake
	// here would change the print spooler of the computer.
	if os.Getenv("CI") == "true" {
		before := serviceConfig(t, "Spooler")
		out, code := s.try("service", "install", "--name", "Spooler", "--account", "LocalSystem", "--start", "manual",
			"--port", strconv.Itoa(s.port), s.dir)
		if code == 0 || !strings.Contains(out, "does not run runnel") {
			t.Errorf("install --name Spooler: exit code %d\n%s", code, out)
		}
		if after := serviceConfig(t, "Spooler"); after != before {
			t.Errorf("Spooler changed: %q, before %q", after, before)
		}
	}
}

// buildVersion builds runnel.exe with the given version into a temporary folder.
func buildVersion(t *testing.T, version string) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "runnel.exe")
	ldflags := "-X github.com/runnelhq/runnel/internal/version.Version=" + version
	if out, err := exec.Command("go", "build", "-ldflags", ldflags, "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatalf("build runnel.exe %s: %v\n%s", version, err, out)
	}
	return exe
}

// renameFile renames a file, for up to 20 seconds again while another process has it open:
// a virus scanner does so for a moment with a new or just started program. A file that the
// running service itself kept from being renamed would still fail the test.
func renameFile(t *testing.T, from, to string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		err := os.Rename(from, to)
		if err == nil {
			return
		}
		inUse := errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED)
		if !inUse || time.Now().After(deadline) {
			t.Fatal(err)
		}
		t.Logf("%v; trying again", err)
		time.Sleep(200 * time.Millisecond)
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(to)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

// serviceConfig returns the command, start type and account of an installed service.
func serviceConfig(t *testing.T, name string) string {
	t.Helper()
	m, err := mgr.Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Disconnect() }()
	svc, err := m.OpenService(name)
	if err != nil {
		t.Skipf("service %s: %v", name, err)
	}
	defer func() { _ = svc.Close() }()
	cfg, err := svc.Config()
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%s start %d as %s", cfg.BinaryPathName, cfg.StartType, cfg.ServiceStartName)
}
