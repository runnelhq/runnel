package sysinfo

import (
	"os"
	"runtime"
	"slices"
	"strconv"
	"time"

	"golang.org/x/sys/unix"
)

// Drives returns where the local drives are mounted.
func Drives() ([]string, error) {
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil, err
	}
	// Containers mount single files such as /etc/hosts.
	return slices.DeleteFunc(parseMounts(string(data)), func(dir string) bool {
		info, err := os.Stat(dir)
		return err == nil && !info.IsDir()
	}), nil
}

// CPU returns the times of all processors.
func CPU() (CPUTimes, error) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return CPUTimes{}, err
	}
	return parseStat(string(data))
}

// Cores returns the number of logical processors.
func Cores() int { return runtime.NumCPU() }

// Memory returns the used and the total main memory in bytes.
func Memory() (used, total uint64, err error) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0, err
	}
	return parseMeminfo(string(data))
}

func osVersion() (string, error) {
	var u unix.Utsname
	if err := unix.Uname(&u); err != nil {
		return "", err
	}
	return unix.ByteSliceToString(u.Release[:]), nil
}

func uptime() (time.Duration, error) {
	data, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0, err
	}
	return parseUptime(string(data))
}

func accountID() string { return strconv.Itoa(os.Geteuid()) }
