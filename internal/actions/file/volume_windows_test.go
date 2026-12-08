package file

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// otherVolumes returns folders on another drive than t.TempDir() (on the CI runners
// the work folder in RUNNER_TEMP is on D:, the temporary folder on C:) and on the
// administrative share of the own computer (\\localhost\C$\…), like a network drive.
func otherVolumes(t *testing.T) map[string]string {
	temp := t.TempDir()
	volume := filepath.VolumeName(temp)
	out := map[string]string{}
	if len(volume) == 2 && volume[1] == ':' {
		share := filepath.Join(t.TempDir(), "share")
		if err := os.Mkdir(share, 0o755); err != nil {
			t.Fatal(err)
		}
		out["share"] = `\\localhost\` + strings.ToUpper(volume[:1]) + `$` + share[len(volume):]
	}
	candidates := []string{os.Getenv("RUNNER_TEMP")}
	for c := 'C'; c <= 'Z'; c++ {
		candidates = append(candidates, string(c)+`:\`)
	}
	for _, c := range candidates {
		if c == "" || strings.EqualFold(filepath.VolumeName(c), volume) {
			continue
		}
		if dir, err := os.MkdirTemp(c, "runnel-move-"); err == nil {
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			out["other drive "+filepath.VolumeName(c)] = dir
			break
		}
	}
	if len(out) == 0 {
		t.Skip("no other drive and no share")
	}
	return out
}
