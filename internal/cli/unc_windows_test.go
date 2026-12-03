package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestUNCPath (W12, in part): the project is reached through the administrative share
// of the own computer (\\localhost\C$\…), i.e. as a UNC path like a network drive.
func TestUNCPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo")
	mustInit(t, dir)
	volume := filepath.VolumeName(dir)
	if len(volume) != 2 || volume[1] != ':' {
		t.Fatalf("temporary folder %s is not on a drive letter", dir)
	}
	unc := `\\localhost\` + strings.ToUpper(volume[:1]) + `$` + dir[len(volume):]
	validateAndRun(t, unc)
}
