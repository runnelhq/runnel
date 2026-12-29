package sysinfo

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32                 = windows.NewLazySystemDLL("kernel32.dll")
	procGetSystemTimes       = kernel32.NewProc("GetSystemTimes")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
)

// Disk returns the bytes free for the user and the size of the disk of dir: a drive, a
// folder or a share.
func Disk(dir string) (free, total uint64, err error) {
	if !strings.HasSuffix(dir, `\`) && !strings.HasSuffix(dir, "/") {
		dir += `\` // needed for a share
	}
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, 0, err
	}
	if err := windows.GetDiskFreeSpaceEx(p, &free, &total, nil); err != nil {
		return 0, 0, err
	}
	return free, total, nil
}

// Drives returns the drives built into this computer, e.g. C:\, without network drives,
// USB sticks and DVDs.
func Drives() ([]string, error) {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil, err
	}
	var out []string
	for i := range 26 {
		if mask&(1<<i) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		p, err := windows.UTF16PtrFromString(root)
		if err != nil {
			return nil, err
		}
		if windows.GetDriveType(p) == windows.DRIVE_FIXED {
			out = append(out, root)
		}
	}
	return out, nil
}

// CPU returns the times of all processors.
func CPU() (CPUTimes, error) {
	var idle, kernel, user windows.Filetime
	r, _, err := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user))) //nolint:gosec // out parameters of the Windows API
	if r == 0 {
		return CPUTimes{}, err
	}
	// The time of the kernel contains the idle time.
	return CPUTimes{Idle: ticks(idle), Total: ticks(kernel) + ticks(user)}, nil
}

// ticks is a length of time in units of 100 ns.
func ticks(t windows.Filetime) uint64 {
	return uint64(t.HighDateTime)<<32 | uint64(t.LowDateTime)
}

// Cores returns the number of logical processors, also beyond the 64 of a group.
func Cores() int {
	if n := windows.GetActiveProcessorCount(windows.ALL_PROCESSOR_GROUPS); n > 0 {
		return int(n)
	}
	return runtime.NumCPU()
}

// memoryStatus is MEMORYSTATUSEX.
type memoryStatus struct {
	length, load                                       uint32
	totalPhys, availPhys, totalPageFile, availPageFile uint64
	totalVirtual, availVirtual, availExtendedVirtual   uint64
}

// Memory returns the used and the total main memory in bytes.
func Memory() (used, total uint64, err error) {
	var m memoryStatus
	m.length = uint32(unsafe.Sizeof(m))
	r, _, err := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m))) //nolint:gosec // as above
	if r == 0 {
		return 0, 0, err
	}
	return m.totalPhys - min(m.availPhys, m.totalPhys), m.totalPhys, nil
}

func osVersion() (string, error) {
	v := windows.RtlGetVersion()
	return fmt.Sprintf("%d.%d.%d", v.MajorVersion, v.MinorVersion, v.BuildNumber), nil
}

func uptime() (time.Duration, error) { return windows.DurationSinceBoot(), nil }

func accountID() string { return os.Getenv("USERNAME") }
