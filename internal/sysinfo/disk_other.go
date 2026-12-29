//go:build !linux && !darwin && !windows

package sysinfo

// Disk is not available on this system.
func Disk(string) (free, total uint64, err error) { return 0, 0, ErrNotAvailable }
