package sysinfo

import (
	"errors"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	for _, c := range []struct {
		from, to CPUTimes
		want     float64
		ok       bool
	}{
		{CPUTimes{100, 200}, CPUTimes{175, 300}, 25, true},
		{CPUTimes{0, 0}, CPUTimes{0, 100}, 100, true},
		{CPUTimes{100, 200}, CPUTimes{300, 300}, 0, true},  // more idle than time in total
		{CPUTimes{100, 200}, CPUTimes{90, 300}, 100, true}, // idle went back
		{CPUTimes{100, 200}, CPUTimes{100, 200}, 0, false},
		{CPUTimes{0, 0}, CPUTimes{0, 0}, 0, false}, // the system does not count
		{CPUTimes{100, 200}, CPUTimes{50, 100}, 0, false},
	} {
		if got, ok := Load(c.from, c.to); got != c.want || ok != c.ok {
			t.Errorf("Load(%v, %v) = %v %v, want %v %v", c.from, c.to, got, ok, c.want, c.ok)
		}
	}
}

func TestParseStat(t *testing.T) {
	got, err := parseStat("cpu  100 20 30 800 50 1 2 3 40 5\ncpu0 1 2 3 4\n")
	if err != nil || got != (CPUTimes{Idle: 850, Total: 1006}) { // the guests 40 and 5 are part of user
		t.Errorf("%+v %v", got, err)
	}
	for _, text := range []string{"", "cpu0 1 2 3 4 5", "cpu 1 2", "cpu 1 2 x 4 5", "cpu 1 2 3 -4 5"} {
		if _, err := parseStat(text); err == nil {
			t.Errorf("%q: no error", text)
		}
	}
}

func TestParseMeminfo(t *testing.T) {
	used, total, err := parseMeminfo("MemTotal:       16000 kB\nMemFree:  100 kB\nMemAvailable:    4000 kB\n")
	if err != nil || used != 12000*1024 || total != 16000*1024 {
		t.Errorf("%d of %d, %v", used, total, err)
	}
	for _, text := range []string{"", "MemTotal: 16000 kB\nMemFree: 100 kB\n", "MemTotal: x kB\nMemAvailable: 1 kB", "MemTotal: 0 kB\nMemAvailable: 0 kB"} {
		if _, _, err := parseMeminfo(text); err == nil {
			t.Errorf("%q: no error", text)
		}
	}
}

func TestParseUptime(t *testing.T) {
	if got, err := parseUptime("12345.67 99999.00\n"); err != nil || got.Round(time.Millisecond) != 12345670*time.Millisecond {
		t.Errorf("%v %v", got, err)
	}
	for _, text := range []string{"", "x 1", "-1 1", "NaN 1", "1e300 1"} {
		if _, err := parseUptime(text); err == nil {
			t.Errorf("%q: no error", text)
		}
	}
}

func TestParseMounts(t *testing.T) {
	const text = `21 1 8:2 / / rw,relatime shared:1 - ext4 /dev/sda2 rw
22 21 0:5 / /proc rw - proc proc rw
23 21 0:6 / /tmp rw - tmpfs tmpfs rw
24 21 8:1 / /boot/efi rw - vfat /dev/sda1 rw
25 21 8:17 / /my\040data rw - xfs /dev/sdb1 rw
26 21 8:17 /sub /srv/longer/bind rw - xfs /dev/sdb1 rw
27 21 8:2 /home /home rw - ext4 /dev/sda2 rw
28 21 7:0 / /snap/core/1 ro - squashfs /dev/loop0 ro
29 21 0:50 / /mnt/share rw - cifs //server/share rw
30 21 0:51 / /mnt/nfs rw - nfs4 server:/export rw
31 21 0:52 / /tank rw - zfs tank rw
broken line
`
	if got, want := parseMounts(text), []string{"/", "/boot/efi", "/my data", "/tank"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	// In a container / is no device.
	if got, want := parseMounts("1 0 0:9 / / rw - overlay overlay rw\n2 1 8:1 / /data rw - ext4 /dev/sda1 rw\n"), []string{"/", "/data"}; !slices.Equal(got, want) {
		t.Errorf("container: got %q, want %q", got, want)
	}
}

func FuzzProc(f *testing.F) {
	f.Add("cpu  100 20 30 800 50 1 2 3 40 5\n")
	f.Add("MemTotal: 16000 kB\nMemAvailable: 4000 kB\n")
	f.Add("12345.67 99999.00\n")
	f.Add(`25 21 8:17 / /my\040data rw - xfs /dev/sdb1 rw` + "\n")
	f.Fuzz(func(t *testing.T, text string) {
		if c, err := parseStat(text); err == nil {
			_, _ = Load(CPUTimes{}, c)
		}
		if used, total, err := parseMeminfo(text); err == nil && used > total {
			t.Errorf("used %d of %d", used, total)
		}
		if d, err := parseUptime(text); err == nil && d < 0 {
			t.Errorf("uptime %v", d)
		}
		if m := parseMounts(text); !slices.Contains(m, "/") {
			t.Errorf("mounts %q", m)
		}
	})
}

// The real values of this computer are plausible (Linux and Windows).
func TestThisComputer(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("only for Linux and Windows")
	}
	free, total, err := Disk(t.TempDir())
	if err != nil || total == 0 || free > total {
		t.Errorf("disk: %d of %d, %v", free, total, err)
	}
	if _, _, err := Disk(t.TempDir() + "/none"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing folder: %v", err)
	}
	drives, err := Drives()
	if err != nil || len(drives) == 0 {
		t.Errorf("drives: %q %v", drives, err)
	}
	if runtime.GOOS == "windows" && !slices.ContainsFunc(drives, func(d string) bool { return strings.EqualFold(d, `C:\`) }) {
		t.Errorf("no C: in %q", drives)
	}
	used, total, err := Memory()
	if err != nil || used == 0 || used > total || total < 64<<20 {
		t.Errorf("memory: %d of %d, %v", used, total, err)
	}
	from, err := CPU()
	if err != nil || from.Total == 0 || from.Idle > from.Total {
		t.Errorf("cpu: %+v %v", from, err)
	}
	time.Sleep(200 * time.Millisecond)
	to, err := CPU()
	if load, ok := Load(from, to); err != nil || !ok || load < 0 || load > 100 {
		t.Errorf("load: %v %v %v", load, ok, err)
	}
	if Cores() < 1 {
		t.Errorf("cores: %d", Cores())
	}
	i, err := Read()
	if err != nil || i.Hostname == "" || i.OS != runtime.GOOS || i.OSVersion == "" || i.Arch == "" || i.User == "" || i.Uptime <= 0 {
		t.Errorf("info: %+v %v", i, err)
	}
	t.Logf("%+v; %d cores; drives %q; memory %d of %d", i, Cores(), drives, used, total)
}
