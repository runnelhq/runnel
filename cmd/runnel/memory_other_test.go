//go:build !linux && !windows

package main

import (
	"os"
	"testing"
)

// watchMemory: the peak memory is measured on Linux and Windows only.
func watchMemory(t *testing.T, _ *os.Process) func(*os.ProcessState) uint64 {
	t.Skip("peak memory is measured on Linux and Windows")
	return nil
}
