package shell

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/paths"
	"github.com/runnelhq/runnel/internal/proc"
)

// fakePowerShell is the mode "pwsh" of the test binary: it writes the arguments, stdin,
// the files it was given to run and its working folder as JSON, like PowerShell would
// run them, and ends with the exit code from EXIT.
func fakePowerShell() {
	args := os.Args[1:]
	stdin, _ := io.ReadAll(os.Stdin)
	file := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	wd, _ := os.Getwd()
	out := map[string]any{"args": args, "stdin": string(stdin), "dir": filepath.Base(wd), "token": os.Getenv("TOKEN")}
	if n := len(args); n >= 2 {
		out["runner"], out["script"], out["scriptPath"] = file(args[n-2]), file(args[n-1]), args[n-1]
	}
	_ = json.NewEncoder(os.Stdout).Encode(out)
	var code int
	_, _ = fmt.Sscan(os.Getenv("EXIT"), &code)
	os.Exit(code)
}

// withFakePowerShell puts a copy of the test binary as pwsh first in PATH, so that
// shell.powershell runs it without PowerShell installed.
func withFakePowerShell(t *testing.T) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	name := "pwsh"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(bin, name), data, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("RUNNEL_SHELL_HELPER", "pwsh")
}

// fakeOutput is what fakePowerShell received.
type fakeOutput struct {
	Args       []string `json:"args"`
	Stdin      string   `json:"stdin"`
	Dir        string   `json:"dir"`
	Token      string   `json:"token"`
	Runner     string   `json:"runner"`
	Script     string   `json:"script"`
	ScriptPath string   `json:"scriptPath"`
}

func parseFake(t *testing.T, out map[string]any) fakeOutput {
	t.Helper()
	var f fakeOutput
	if err := json.Unmarshal([]byte(out["stdout"].(string)), &f); err != nil {
		t.Fatalf("stdout %q: %v", out["stdout"], err)
	}
	return f
}

const bom = "\xEF\xBB\xBF"

// shell.powershell starts PowerShell with the start script and the script, both in UTF-8
// with BOM, and the parameters as JSON on stdin; the values of env never appear in the
// output; workdir is relative to the project folder.
func TestPowerShellCommand(t *testing.T) {
	withFakePowerShell(t)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "work"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, logs, err := powershell(t, dir, map[string]any{"script": "param($N) $N + 1 # Grüße",
		"params": map[string]any{"N": 41, "List": []any{"a", true}}, "env": map[string]any{"TOKEN": "s3cret-value"}, "workdir": "work"})
	if err != nil {
		t.Fatalf("%v %#v", err, out)
	}
	f := parseFake(t, out)
	if len(f.Args) != 7 || strings.Join(f.Args[:5], " ") != "-NoProfile -NonInteractive -ExecutionPolicy Bypass -File" {
		t.Errorf("args %q", f.Args)
	}
	if f.Script != bom+"param($N) $N + 1 # Grüße" || f.Runner != bom+runnerScript {
		t.Errorf("files: script %q, runner with BOM %v", f.Script, strings.HasPrefix(f.Runner, bom))
	}
	var params map[string]any
	if err := json.Unmarshal([]byte(f.Stdin), &params); err != nil || params["N"] != float64(41) || fmt.Sprint(params["List"]) != "[a true]" {
		t.Errorf("stdin %q: %v", f.Stdin, err)
	}
	if f.Dir != "work" || f.Token != "***" || strings.Contains(out["stdout"].(string), "s3cret-value") {
		t.Errorf("dir %q, token %q", f.Dir, f.Token)
	}
	if !strings.HasPrefix(logs[0], "starting the script with pwsh") || !strings.HasSuffix(logs[0], " and 2 parameters") || !strings.Contains(logs[len(logs)-1], "the script ended with exit code 0") {
		t.Errorf("logs %q", logs)
	}
	// The temporary folder with the scripts is removed after the run.
	if _, err := os.Stat(filepath.Dir(f.ScriptPath)); !os.IsNotExist(err) {
		t.Errorf("temporary folder left: %v", err)
	}

	// Without params stdin is an empty object, and the project folder is the working folder.
	out, logs, err = powershell(t, dir, map[string]any{"script": "x", "edition": "pwsh"})
	if err != nil {
		t.Fatal(err)
	}
	if f := parseFake(t, out); f.Stdin != "{}" || f.Dir != filepath.Base(dir) {
		t.Errorf("no params: stdin %q, dir %q", f.Stdin, f.Dir)
	}
	if !strings.HasSuffix(logs[0], " and 0 parameters") {
		t.Errorf("logs %q", logs)
	}

	// A script file is passed as it is, relative to the project folder, and named in the log.
	if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "scripts", "job.ps1"), []byte("'job'"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, logs, err = powershell(t, dir, map[string]any{"file": "scripts/job.ps1", "params": map[string]any{"One": 1}})
	if err != nil {
		t.Fatal(err)
	}
	if f := parseFake(t, out); f.Script != "'job'" || f.ScriptPath != filepath.Join(dir, "scripts", "job.ps1") {
		t.Errorf("file: %q %q", f.Script, f.ScriptPath)
	}
	if !strings.HasPrefix(logs[0], "starting job.ps1 with pwsh") || !strings.HasSuffix(logs[0], " and 1 parameter") || !strings.Contains(logs[len(logs)-1], "job.ps1 ended with exit code 0") {
		t.Errorf("logs %q", logs)
	}
	if _, _, err := powershell(t, dir, map[string]any{"file": "scripts/missing.ps1"}); err == nil || err.Error() != "script file scripts/missing.ps1 not found" {
		t.Errorf("missing file: %v", err)
	}
}

// An exit code other than 0 fails with the output; with format: json stdout must hold JSON.
func TestPowerShellResult(t *testing.T) {
	withFakePowerShell(t)
	dir := t.TempDir()
	t.Setenv("EXIT", "4")
	out, _, err := powershell(t, dir, map[string]any{"script": "exit 4"})
	if err == nil || !strings.Contains(err.Error(), "the script ended with exit code 4") || out["exitCode"] != int64(4) {
		t.Errorf("exit 4: %v %#v", err, out)
	}
	t.Setenv("EXIT", "0")
	out, _, err = powershell(t, dir, map[string]any{"script": "x", "format": "json"})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := out["value"].(map[string]any); !ok || v["dir"] != filepath.Base(dir) {
		t.Errorf("json: %#v", out["value"])
	}
}

// A cancelled run does not start PowerShell; a maxOutput from a variable is checked when it runs.
func TestPowerShellBeforeStart(t *testing.T) {
	withFakePowerShell(t)
	ctx, cancel := context.WithCancel(paths.WithBase(context.Background(), t.TempDir()))
	cancel()
	a, err := newPowershell(map[string]any{"script": "x"})
	if err != nil {
		t.Fatal(err)
	}
	ec := &action.ExecContext{Log: func(slog.Level, string) {}}
	if _, err := a.Execute(ctx, ec); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	// ${…} in maxOutput is left for the run; what it resolves to must still be a size.
	a, err = newPowershell(map[string]any{"script": "x", "maxOutput": "${limit}"})
	if err != nil {
		t.Fatalf("variable in maxOutput: %v", err)
	}
	if _, err := a.Execute(paths.WithBase(context.Background(), t.TempDir()), ec); err == nil || !strings.Contains(err.Error(), "maxOutput") {
		t.Errorf("unresolved maxOutput: %v", err)
	}
	if _, err := newPowershell(map[string]any{"script": "x", "maxOutput": "2GB"}); err == nil || !strings.Contains(err.Error(), "larger than 1GB") {
		t.Errorf("maxOutput 2GB: %v", err)
	}
}

// Without PowerShell, the action fails with what to install, before anything is written.
func TestPowerShellMissing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows PowerShell is always there")
	}
	t.Setenv("PATH", t.TempDir())
	for edition, want := range map[string]string{
		editionAuto:    "exists only on Windows; install PowerShell 7 (pwsh)",
		editionPwsh:    "PowerShell 7 (pwsh) is not installed",
		editionWindows: "exists only on Windows",
	} {
		_, _, err := powershell(t, t.TempDir(), map[string]any{"script": "x", "edition": edition})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("edition %s: %v, want %q", edition, err, want)
		}
	}
}

// The message of a failed program shows only the last five lines of stderr.
func TestRunLastLines(t *testing.T) {
	_, _, err := run(t, t.TempDir(), "lines", map[string]any{})
	if err == nil || !strings.HasSuffix(err.Error(), "ended with exit code 2: line 4\nline 5\nline 6\nline 7\nline 8") {
		t.Errorf("%q", err)
	}
	for text, want := range map[string]string{"": "", "\n\n": "", " only \n": ": only", "a\r\nb\r\n": ": a\nb"} {
		if got := lastLines(text, 5); got != want {
			t.Errorf("lastLines(%q) = %q, want %q", text, got, want)
		}
	}
}

// Output beyond maxOutput is dropped, marked as truncated and logged as a warning.
func TestRunTruncated(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("RUNNEL_SHELL_HELPER", "big")
	a, err := newRun(map[string]any{"program": self, "maxOutput": "1KB"})
	if err != nil {
		t.Fatal(err)
	}
	var warnings []string
	ec := &action.ExecContext{Log: func(l slog.Level, m string) {
		if l == slog.LevelWarn {
			warnings = append(warnings, m)
		}
	}}
	res, err := a.Execute(paths.WithBase(context.Background(), t.TempDir()), ec)
	if err != nil {
		t.Fatal(err)
	}
	out := res.Output.(map[string]any)
	if out["truncated"] != true || len(out["stdout"].(string)) > 1024 {
		t.Errorf("truncated %v, %d bytes", out["truncated"], len(out["stdout"].(string)))
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "was longer than 1024 bytes; the rest was dropped") {
		t.Errorf("warnings %q", warnings)
	}
	if maxOutput(0) != proc.DefaultMaxOutput || maxOutput(10) != 10 {
		t.Error("maxOutput")
	}
}

// shell.run: a cancelled run starts nothing; a program that does not exist and an
// unresolved maxOutput fail; input is passed on stdin.
func TestRunBeforeStart(t *testing.T) {
	ec := &action.ExecContext{Log: func(slog.Level, string) {}}
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(paths.WithBase(context.Background(), dir))
	cancel()
	a, _ := newRun(map[string]any{"program": "x"})
	if _, err := a.Execute(ctx, ec); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	a, _ = newRun(map[string]any{"program": "./no-such-program"})
	if _, err := a.Execute(paths.WithBase(context.Background(), dir), ec); err == nil {
		t.Error("missing program started")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	a, err = newRun(map[string]any{"program": self, "maxOutput": "${limit}"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Execute(paths.WithBase(context.Background(), dir), ec); err == nil || !strings.Contains(err.Error(), "maxOutput") {
		t.Errorf("unresolved maxOutput: %v", err)
	}
}

// Register adds both actions of the namespace.
func TestRegister(t *testing.T) {
	r := action.NewRegistry()
	Register(r)
	for _, typ := range []string{"shell.run", "shell.powershell"} {
		if _, ok := r.Lookup(typ); !ok {
			t.Errorf("%s not registered", typ)
		}
	}
}
