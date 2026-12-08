package main

import (
	"os"
	"syscall"
	"testing"
)

// watchMemory returns a function that gives the peak memory (resident set) of the
// process after it ended; Linux keeps it in the resource usage.
func watchMemory(*testing.T, *os.Process) func(*os.ProcessState) uint64 {
	return func(s *os.ProcessState) uint64 {
		u, ok := s.SysUsage().(*syscall.Rusage)
		if !ok {
			return 0
		}
		return uint64(u.Maxrss) * 1024 // kilobytes
	}
}
