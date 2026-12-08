package triggers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSchedulerFileShare (W47, in part): a file trigger watches a folder on a share
// (UNC path); here the administrative share of the own computer (\\localhost\C$\…).
// The run gets the path of the file on the share.
func TestSchedulerFileShare(t *testing.T) {
	local := t.TempDir()
	volume := filepath.VolumeName(local)
	if len(volume) != 2 || volume[1] != ':' {
		t.Fatalf("temporary folder %s is not on a drive letter", local)
	}
	share := `\\localhost\` + strings.ToUpper(volume[:1]) + `$` + local[len(volume):]
	trigger := "kind: Trigger\napiVersion: runnel/v1\ntype: file\nworkflow: job\nwith:\n  folder: '" + share + "'\n  pattern: \"*.csv\"\n  param: FILE\n"
	_, f, s, now := setup(t, map[string]string{"share.trigger.yaml": trigger})
	if err := os.WriteFile(filepath.Join(local, "orders-1.csv"), []byte("id\n1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.Tick(*now)
	pollFiles(s, now)
	if f.count() != 1 || f.params[0]["FILE"] != filepath.Join(share, "orders-1.csv") {
		t.Fatalf("started %v, logs %v", f.params, f.logs)
	}
	if info := s.List()[0]; info.Schedule != "new *.csv in "+share {
		t.Errorf("schedule %q", info.Schedule)
	}
}
