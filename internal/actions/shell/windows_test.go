//go:build windows

package shell

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/paths"
)

// The tests in this file start programs of Windows as the manual test W58 does
// (TESTPLAN): robocopy, a batch file, the output of cmd.exe in the OEM code page and a
// program that never ends.

// execWith runs shell.run with the configuration with in the project folder dir.
func execWith(t *testing.T, dir string, with map[string]any) (map[string]any, error) {
	t.Helper()
	a, err := newRun(with)
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.Execute(paths.WithBase(context.Background(), dir), &action.ExecContext{Log: func(slog.Level, string) {}})
	out, _ := res.Output.(map[string]any)
	return out, err
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// W58 (1): robocopy reports copied files with exit code 1, which okCodes accepts.
func TestWindowsRobocopy(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "a", "orders.csv"), "id\n1\n")
	out, err := execWith(t, dir, map[string]any{"program": "robocopy", "args": []any{"a", "b", "/MIR"}, "okCodes": []any{0, 1, 2, 3}})
	if err != nil || out["exitCode"] != int64(1) {
		t.Fatalf("robocopy: %v %#v", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "b", "orders.csv")); err != nil {
		t.Errorf("not copied: %v", err)
	}
	// Without okCodes, exit code 1 is a failure.
	if _, err := execWith(t, dir, map[string]any{"program": "robocopy", "args": []any{"a", "c", "/MIR"}}); err == nil || !strings.Contains(err.Error(), "exit code 1") {
		t.Errorf("robocopy without okCodes: %v", err)
	}
}

// W58 (2): a batch file runs with a plain argument; one with & does not start.
func TestWindowsBatch(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "job.bat"), "@echo off\r\necho %1\r\n")
	out, err := execWith(t, dir, map[string]any{"program": "./job.bat", "args": []any{"hallo"}})
	if err != nil || strings.TrimSpace(out["stdout"].(string)) != "hallo" {
		t.Errorf("job.bat hallo: %v %#v", err, out)
	}
	if _, err := execWith(t, dir, map[string]any{"program": "./job.bat", "args": []any{"a & dir"}}); err == nil || !strings.Contains(err.Error(), "which cmd.exe interprets") {
		t.Errorf("job.bat with &: %v", err)
	}
}

// W58 (3): cmd.exe writes into a pipe in the OEM code page; the umlauts arrive intact.
func TestWindowsOEMOutput(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "Übersicht"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := execWith(t, dir, map[string]any{"program": "cmd", "args": []any{"/c", "dir", "/b"}})
	if err != nil || !strings.Contains(out["stdout"].(string), "Übersicht") {
		t.Errorf("cmd /c dir: %v %q", err, out["stdout"])
	}
}

// W58 (4): ping -t never ends; the timeout ends it and the run goes on.
func TestWindowsTimeout(t *testing.T) {
	start := time.Now()
	_, err := execWith(t, t.TempDir(), map[string]any{"program": "ping", "args": []any{"-t", "localhost"}, "timeout": "2s"})
	if err == nil || !strings.Contains(err.Error(), "took longer than 2s") || time.Since(start) > 20*time.Second {
		t.Errorf("ping -t: %v after %s", err, time.Since(start))
	}
}
