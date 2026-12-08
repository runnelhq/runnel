package cli

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/runnelhq/runnel/internal/scaffold"
)

// The tests in this file automate what the manual tests W11, W13 and W71 of the
// TESTPLAN checked by hand: files saved by Windows editors and folders with spaces
// and umlauts. They run on Windows in the CI as well.

// mustInit creates a project with "runnel init" in dir and fails the test otherwise.
func mustInit(t *testing.T, dir string) {
	t.Helper()
	if code, out, errOut := run(t, "init", dir); code != 0 || errOut != "" {
		t.Fatalf("init %s: exit code %d, stderr %q, stdout:\n%s", dir, code, errOut, out)
	}
}

// validateAndRun checks the project in dir and runs its example workflow.
func validateAndRun(t *testing.T, dir string) {
	t.Helper()
	code, out, errOut := run(t, "validate", "--strict", dir)
	if code != 0 || out != "1 workflow file checked: 0 errors, 0 warnings\n" {
		t.Errorf("validate: exit code %d, stderr %q, stdout:\n%s", code, errOut, out)
	}
	code, out, errOut = run(t, "run", "--history", "none", filepath.Join(dir, filepath.FromSlash(scaffold.ExampleWorkflow)))
	if code != 0 || !strings.Contains(out+errOut, "Hello, World! (development)") {
		t.Errorf("run: exit code %d, output:\n%s%s", code, out, errOut)
	}
}

func encodeUTF16LE(s string) []byte {
	out := []byte{0xFF, 0xFE}
	for _, u := range utf16.Encode([]rune(s)) {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return out
}

// TestNotepadEncodings (W11): Notepad saves as "UTF-8 with BOM" or "Unicode" (UTF-16 LE)
// with CRLF; a project whose files were saved like that validates and runs.
func TestNotepadEncodings(t *testing.T) {
	for name, encode := range map[string]func(string) []byte{
		"utf-8 with BOM": func(s string) []byte { return append([]byte{0xEF, 0xBB, 0xBF}, s...) },
		"unicode":        encodeUTF16LE,
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "demo")
			mustInit(t, dir)
			for _, file := range []string{"project.yaml", "environments/dev.environment.yaml", scaffold.ExampleWorkflow} {
				path := filepath.Join(dir, filepath.FromSlash(file))
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				crlf := strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n", "\r\n")
				if err := os.WriteFile(path, encode(crlf), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			validateAndRun(t, dir)
		})
	}
}

// TestFolderWithSpacesAndUmlauts (W13, W71): "runnel init" in "Mein Projekt Müller"
// names the project after the folder, writes UTF-8 without BOM, and the project
// validates and runs from there; a second init is refused.
func TestFolderWithSpacesAndUmlauts(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Mein Projekt Müller")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := run(t, "init", dir)
	if code != 0 || !strings.Contains(out, `Created project "mein-projekt-müller" in `+dir) {
		t.Fatalf("init: exit code %d, stderr %q, stdout:\n%s", code, errOut, out)
	}
	for _, file := range []string{"project.yaml", "environments/dev.environment.yaml", scaffold.ExampleWorkflow, ".gitignore"} {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) {
			t.Errorf("%s starts with a BOM", file)
		}
	}
	project, err := os.ReadFile(filepath.Join(dir, "project.yaml"))
	if err != nil || !strings.Contains(string(project), "mein-projekt-müller") {
		t.Errorf("project.yaml lacks the name with umlaut (%v):\n%s", err, project)
	}
	validateAndRun(t, dir)

	code, out, errOut = run(t, "init", dir)
	if code != exitUsage || out != "" || !strings.Contains(errOut, "is not empty") {
		t.Errorf("second init: exit code %d, stdout %q, stderr %q", code, out, errOut)
	}
}
