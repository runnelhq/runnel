package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/history"
)

// TestRunsFromOlderRelease: a run history written by v0.1.0-alpha.13 (the first release
// with the field names of R5c) is read by this version unchanged – runs, the state of
// their actions and their log – and the run that was running when its process was
// killed is marked as failed. The file in testdata was made with the alpha.13 binary:
// "runnel run --history-dir" of hello (with environment, parameter and output), fail
// (an action fails), numbers (a pipeline) and wait (killed while it waited).
func TestRunsFromOlderRelease(t *testing.T) {
	// Times of the log come from the history in local time; UTC keeps the golden file the same everywhere.
	local := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = local })

	project := filepath.Join(t.TempDir(), "demo")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "project.yaml"), []byte("kind: Project\napiVersion: runnel/v1\nname: demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	dir, err := history.ProjectDir(base, project)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join("testdata", "history", "alpha13.runs.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, history.FileName), data, 0o600); err != nil {
		t.Fatal(err)
	}

	var got strings.Builder
	code, out, errOut := run(t, "runs", "--json", "--history-dir", base, project)
	if code != 0 {
		t.Fatalf("runs: exit code %d, stderr %q", code, errOut)
	}
	got.WriteString(out)
	var list struct {
		Runs []struct {
			ID string `json:"id"`
		} `json:"runs"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil || len(list.Runs) != 4 {
		t.Fatalf("runs: %v, %d runs:\n%s", err, len(list.Runs), out)
	}
	for _, r := range list.Runs {
		code, out, errOut := run(t, "runs", "--json", "--history-dir", base, project, r.ID)
		if code != 0 {
			t.Fatalf("runs %s: exit code %d, stderr %q", r.ID, code, errOut)
		}
		got.WriteString(out)
	}
	compareGolden(t, filepath.Join("history", "alpha13.golden.json"), got.String())
}
