package main

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/cli"
)

// asRunnel makes the test binary act as runnel.exe when started by the tests below.
const asRunnel = "RUNNEL_TEST_AS_MAIN"

func TestMain(m *testing.M) {
	if os.Getenv(asRunnel) == "1" {
		os.Exit(run())
	}
	os.Exit(m.Run())
}

const waitWorkflow = `kind: Workflow
apiVersion: runnel/v1
name: wait
actions:
  - { id: start, type: core.start }
  - { id: wait, type: core.wait, with: { duration: 1h } }
links:
  - { from: start, to: wait }
`

// TestInterrupt: Ctrl+C (Windows: Ctrl+Break to the process group, which Go also
// delivers as os.Interrupt) cancels a running workflow cleanly with exit code 130.
// Before, this was only covered by the manual tests W9 and W10 (TESTPLAN K12).
func TestInterrupt(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "wait.workflow.yaml")
	if err := os.WriteFile(file, []byte(waitWorkflow), 0o644); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "run", "--history", "none", file)
	cmd.Env = append(os.Environ(), asRunnel+"=1", "LOCALAPPDATA="+dir, "XDG_STATE_HOME="+dir)
	newProcessGroup(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })

	// The signal handler is set up before the run starts; wait until it has.
	var out strings.Builder
	lines := bufio.NewScanner(stdout)
	for lines.Scan() {
		out.WriteString(lines.Text() + "\n")
		if strings.Contains(lines.Text(), `workflow "wait" started`) {
			break
		}
	}
	if err := interrupt(cmd.Process); err != nil {
		t.Fatalf("send interrupt: %v", err)
	}
	rest, _ := io.ReadAll(stdout)
	out.Write(rest)

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if exitErr := (*exec.ExitError)(nil); err != nil && !errors.As(err, &exitErr) {
			t.Fatalf("wait for runnel: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("runnel did not end after the interrupt; output:\n%s%s", out.String(), errOut.String())
	}
	if code := cmd.ProcessState.ExitCode(); code != cli.ExitCancelled {
		t.Errorf("exit code %d, want %d", code, cli.ExitCancelled)
	}
	if !strings.Contains(out.String(), `workflow "wait" cancelled after`) || !strings.Contains(errOut.String(), "Cancelling...") {
		t.Errorf("output:\n%s%s", out.String(), errOut.String())
	}
}
