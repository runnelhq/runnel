//go:build !linux && !windows

package sysinfo

import (
	"runtime"
	"time"
)

// Drives is not available on this system.
func Drives() ([]string, error) { return nil, ErrNotAvailable }

// CPU is not available on this system.
func CPU() (CPUTimes, error) { return CPUTimes{}, ErrNotAvailable }

// Cores returns the number of logical processors.
func Cores() int { return runtime.NumCPU() }

// Memory is not available on this system.
func Memory() (used, total uint64, err error) { return 0, 0, ErrNotAvailable }

func osVersion() (string, error) { return "", ErrNotAvailable }

func uptime() (time.Duration, error) { return 0, ErrNotAvailable }

func accountID() string { return "" }
