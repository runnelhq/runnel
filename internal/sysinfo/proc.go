package sysinfo

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The files of /proc are read on every system, so that the tests of Windows cover them too.

// parseStat reads the first line of /proc/stat: user, nice, system, idle, iowait, irq,
// softirq and steal; the times of guests that follow are part of user already.
func parseStat(text string) (CPUTimes, error) {
	line, _, _ := strings.Cut(text, "\n")
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return CPUTimes{}, errors.New("/proc/stat has no line cpu")
	}
	var t CPUTimes
	for i, s := range f[1:min(len(f), 9)] {
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return CPUTimes{}, fmt.Errorf("/proc/stat: %q is not a number", s)
		}
		t.Total += n
		if i == 3 || i == 4 { // idle and waiting for disks
			t.Idle += n
		}
	}
	return t, nil
}

// parseMeminfo reads /proc/meminfo: used is what programs cannot get any more, so the cache
// of files counts as free.
func parseMeminfo(text string) (used, total uint64, err error) {
	var available uint64
	found := 0
	for line := range strings.Lines(text) {
		name, value, _ := strings.Cut(line, ":")
		if name != "MemTotal" && name != "MemAvailable" {
			continue
		}
		kb, _, _ := strings.Cut(strings.TrimSpace(value), " ")
		n, err := strconv.ParseUint(kb, 10, 53) // times 1024 still fits
		if err != nil {
			return 0, 0, fmt.Errorf("/proc/meminfo: %q is not a number", kb)
		}
		found++
		if name == "MemTotal" {
			total = n * 1024
		} else {
			available = n * 1024
		}
	}
	if found != 2 || total == 0 {
		return 0, 0, errors.New("/proc/meminfo has no MemTotal and MemAvailable")
	}
	return total - min(available, total), total, nil
}

// parseUptime reads /proc/uptime: seconds since the start, then the idle time.
func parseUptime(text string) (time.Duration, error) {
	first, _, _ := strings.Cut(strings.TrimSpace(text), " ")
	s, err := strconv.ParseFloat(first, 64)
	if err != nil || !(s >= 0 && s < 1e9) {
		return 0, fmt.Errorf("/proc/uptime: %q is not a number of seconds", first)
	}
	return time.Duration(s * float64(time.Second)), nil
}

// parseMounts reads /proc/self/mountinfo and returns where the local drives are mounted,
// sorted: / always, and the file systems on a device of this computer, each once at its
// shortest path. Left out are network drives, those of the kernel (proc, tmpfs) and
// images (loop, squashfs, iso9660).
func parseMounts(text string) []string {
	byDevice := map[string]string{}
	var rootDevice string
	for line := range strings.Lines(text) {
		// 36 35 98:0 /mnt1 /mnt2 rw,noatime master:1 - ext3 /dev/root rw,errors=continue
		mount, fs, ok := strings.Cut(line, " - ")
		m, f := strings.Fields(mount), strings.Fields(fs)
		if !ok || len(m) < 5 || len(f) < 2 {
			continue
		}
		dir, typ, device := unescapeMount(m[4]), f[0], unescapeMount(f[1])
		if dir == "/" {
			rootDevice = device // the last one hides those before it
			continue
		}
		if typ != "zfs" && !strings.HasPrefix(device, "/dev/") ||
			strings.HasPrefix(device, "/dev/loop") || typ == "squashfs" || typ == "iso9660" {
			continue
		}
		if old, seen := byDevice[device]; !seen || len(dir) < len(old) {
			byDevice[device] = dir
		}
	}
	delete(byDevice, rootDevice)
	out := []string{"/"}
	for _, dir := range byDevice {
		out = append(out, dir)
	}
	slices.Sort(out)
	return out
}

// unescapeMount resolves the octal escapes of the kernel: \040 is a space.
func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
