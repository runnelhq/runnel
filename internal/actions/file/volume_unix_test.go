//go:build !windows

package file

import (
	"os"
	"syscall"
	"testing"
)

// otherVolumes returns folders on another file system than t.TempDir(), on Linux
// /dev/shm (tmpfs) when it is one.
func otherVolumes(t *testing.T) map[string]string {
	dev := func(path string) (uint64, bool) {
		info, err := os.Stat(path)
		if err != nil {
			return 0, false
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		return uint64(st.Dev), ok //nolint:unconvert // the type of Dev differs between systems
	}
	temp, ok1 := dev(t.TempDir())
	shm, ok2 := dev("/dev/shm")
	if !ok1 || !ok2 || temp == shm {
		t.Skip("no other file system for temporary folders")
	}
	dir, err := os.MkdirTemp("/dev/shm", "runnel-move-")
	if err != nil {
		t.Skipf("cannot write to /dev/shm: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return map[string]string{"other file system": dir}
}
