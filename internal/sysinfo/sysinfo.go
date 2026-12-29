// Package sysinfo reads current values of this computer: free space of disks, processor
// load, memory and what the system is (S97, for system.*; the free space also for the
// health of the server). It uses the Windows API and /proc under Linux, needs no
// administrator and changes nothing.
package sysinfo

import (
	"errors"
	"os"
	"os/user"
	"runtime"
	"time"
)

// ErrNotAvailable is a value that this system does not offer.
var ErrNotAvailable = errors.New("not available on this system")

// CPUTimes are the times all processors have spent since the start of the computer, in a
// unit of the system. Two readings give the load in between (Load).
type CPUTimes struct {
	Idle, Total uint64
}

// Load is the load of the processors between two readings in percent; ok is false when no
// time has passed.
func Load(from, to CPUTimes) (percent float64, ok bool) {
	if to.Total <= from.Total {
		return 0, false
	}
	total := to.Total - from.Total
	// The idle time under Linux can go back a little (waiting for disks).
	idle := uint64(0)
	if to.Idle > from.Idle {
		idle = min(to.Idle-from.Idle, total)
	}
	return 100 * float64(total-idle) / float64(total), true
}

// Info is what this computer is and under which account Runnel runs.
type Info struct {
	Hostname  string
	OS        string // windows, linux
	OSVersion string // Windows: 10.0.26100; Linux: the release of the kernel
	Arch      string // amd64, arm64
	User      string // Windows: DOMAIN\name
	Uptime    time.Duration
}

// Read returns the Info of this computer.
func Read() (Info, error) {
	info := Info{OS: runtime.GOOS, Arch: runtime.GOARCH}
	var err error
	if info.Hostname, err = os.Hostname(); err != nil {
		return Info{}, err
	}
	if info.OSVersion, err = osVersion(); err != nil {
		return Info{}, err
	}
	if info.Uptime, err = uptime(); err != nil {
		return Info{}, err
	}
	info.User = account()
	return info, nil
}

// account is the account Runnel runs as; under Linux its number if it has no name, as in
// some containers.
func account() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	return accountID()
}
