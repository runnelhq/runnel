//go:build !linux && !darwin && !windows

package health

import "errors"

// DiskFree is not available on this system; GET /health says so.
func DiskFree(string) (free, total uint64, err error) {
	return 0, 0, errDiskFree
}

var errDiskFree = errors.New("not available on this system")
