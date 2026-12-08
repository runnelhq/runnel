package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// maxPipelineMemory is the most memory runnel may use for a pipeline of millions of
// records: the records flow through bounded buffers, so the memory does not grow
// with their number (about 40 MB in a normal build, more with the race detector).
const maxPipelineMemory = 400 << 20

// TestPipelineMemory (W34, W41): the example pipelines handle millions of records with
// constant memory, also with several copies of a transform. Measured from outside, as
// the Task Manager shows it: the peak working set of the process.
func TestPipelineMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("millions of records")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	pipelines := filepath.Join("..", "..", "examples", "pipelines", "pipelines")
	for _, tt := range []struct{ file, want string }{
		{"numbers.pipeline.yaml", "read 5000000"},
		{"parallel.pipeline.yaml", "[check] read 5000000, written 1666666"},
	} {
		t.Run(tt.file, func(t *testing.T) {
			dir := t.TempDir()
			cmd := exec.Command(exe, "run", "--history", "none", "--param", "ROWS=5000000", filepath.Join(pipelines, tt.file))
			cmd.Env = append(os.Environ(), asRunnel+"=1", "LOCALAPPDATA="+dir, "XDG_STATE_HOME="+dir)
			var out bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &out
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			peak := watchMemory(t, cmd.Process)
			err := cmd.Wait()
			if err != nil {
				t.Fatalf("%v\n%s", err, out.String())
			}
			if !strings.Contains(out.String(), tt.want) {
				t.Errorf("output without %q:\n%s", tt.want, out.String())
			}
			used := peak(cmd.ProcessState)
			t.Logf("peak memory %d MB", used>>20)
			if used > maxPipelineMemory {
				t.Errorf("peak memory %d MB, want at most %d MB", used>>20, maxPipelineMemory>>20)
			}
		})
	}
}
