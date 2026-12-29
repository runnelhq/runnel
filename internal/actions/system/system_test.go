package system

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/actions/actiontest"
	"github.com/runnelhq/runnel/internal/paths"
	"github.com/runnelhq/runnel/internal/sysinfo"
)

const gb = 1 << 30

// fake is a computer with fixed values; an error replaces all of them.
type fake struct {
	disks  map[string][2]uint64 // free, total; missing: the path does not exist
	drives []string
	cpu    []sysinfo.CPUTimes // one after the other
	err    error
	hang   chan struct{} // Disk waits for it
}

func (f *fake) Info() (sysinfo.Info, error) {
	return sysinfo.Info{Hostname: "ERP01", OS: "windows", OSVersion: "10.0.26100", Arch: "amd64", User: `CONTOSO\svc`, Uptime: 90*time.Minute + 700*time.Millisecond}, f.err
}

func (f *fake) Disk(dir string) (free, total uint64, err error) {
	if f.hang != nil {
		<-f.hang
	}
	d, ok := f.disks[dir]
	if !ok {
		return 0, 0, fs.ErrNotExist
	}
	return d[0], d[1], f.err
}

func (f *fake) Drives() ([]string, error) { return f.drives, f.err }

func (f *fake) CPU() (sysinfo.CPUTimes, error) {
	if len(f.cpu) == 0 {
		return sysinfo.CPUTimes{}, f.err
	}
	c := f.cpu[0]
	f.cpu = f.cpu[1:]
	return c, f.err
}

func (f *fake) Cores() int                              { return 8 }
func (f *fake) Memory() (used, total uint64, err error) { return 5 * gb, 16 * gb, f.err }

func TestInfo(t *testing.T) {
	a := actiontest.New(t, infoDefinition(&fake{}), nil)
	res, logs, err := actiontest.Execute(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	out := res.Output.(map[string]any)
	boot := out["bootTime"].(time.Time)
	if d := time.Since(boot); d < 90*time.Minute || d > 91*time.Minute || boot.Nanosecond() != 0 {
		t.Errorf("bootTime %v", boot)
	}
	delete(out, "bootTime")
	want := map[string]any{"hostname": "ERP01", "os": "windows", "osVersion": "10.0.26100", "arch": "amd64", "user": `CONTOSO\svc`, "uptime": int64(5400)}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("%v", out)
	}
	if len(logs) != 1 || logs[0].Msg != `ERP01: windows 10.0.26100, account CONTOSO\svc, running for 1h30m0s` {
		t.Errorf("%v", logs)
	}
}

func TestMemory(t *testing.T) {
	res, logs, err := actiontest.Execute(context.Background(), actiontest.New(t, memoryDefinition(&fake{}), nil))
	if want := map[string]any{"used": int64(5 * gb), "total": int64(16 * gb), "percent": 31.3}; err != nil || !reflect.DeepEqual(res.Output, want) {
		t.Errorf("%v %v", res.Output, err)
	}
	if len(logs) != 1 || logs[0].Msg != "memory: 31.3 % used (5.0 of 16.0 GB)" {
		t.Errorf("%v", logs)
	}
}

func TestCPU(t *testing.T) {
	src := &fake{cpu: []sysinfo.CPUTimes{{Idle: 100, Total: 200}, {Idle: 133, Total: 300}}}
	start := time.Now()
	res, _, err := actiontest.Execute(context.Background(), actiontest.New(t, cpuDefinition(src), map[string]any{"duration": "100ms"}))
	if want := map[string]any{"percent": 67.0, "cores": int64(8)}; err != nil || !reflect.DeepEqual(res.Output, want) || time.Since(start) < 100*time.Millisecond {
		t.Errorf("%v %v after %v", res.Output, err, time.Since(start))
	}
	for d, want := range map[string]string{"soon": "invalid duration", "10ms": "expected 100ms to 1m", "2m": "expected 100ms to 1m"} {
		if _, _, err := actiontest.Execute(context.Background(), actiontest.New(t, cpuDefinition(src), map[string]any{"duration": d})); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", d, err)
		}
	}
	// A system that does not count: no load of 0.
	if _, _, err := actiontest.Execute(context.Background(), actiontest.New(t, cpuDefinition(&fake{}), map[string]any{"duration": "100ms"})); err == nil || !strings.Contains(err.Error(), "does not count") {
		t.Errorf("without times: %v", err)
	}
}

func TestCPUCancelled(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, err := actiontest.Execute(ctx, actiontest.New(t, cpuDefinition(&fake{cpu: []sysinfo.CPUTimes{{}}}), nil))
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 3*time.Second {
		t.Errorf("%v after %v", err, time.Since(start))
	}
}

func TestDiskPath(t *testing.T) {
	project := t.TempDir()
	ctx := paths.WithBase(context.Background(), project)
	src := &fake{disks: map[string][2]uint64{filepath.Join(project, "out"): {gb, 8 * gb}, project: {2 * gb, 8 * gb}, filepath.Join(project, "odd"): {0, 0}}}
	res, logs, err := actiontest.Execute(ctx, actiontest.New(t, diskDefinition(src), map[string]any{"path": "out"}))
	if want := map[string]any{"free": int64(gb), "total": int64(8 * gb), "percentFree": 12.5}; err != nil || !reflect.DeepEqual(res.Output, want) {
		t.Errorf("%v %v", res.Output, err)
	}
	if len(logs) != 1 || logs[0].Msg != "out: 12.5 % free (1.0 of 8.0 GB)" {
		t.Errorf("%v", logs)
	}
	for p, want := range map[string]string{
		"none": `cannot measure the free space of "none": the path does not exist`,
		"odd":  "does not tell its size",
	} {
		if _, _, err := actiontest.Execute(ctx, actiontest.New(t, diskDefinition(src), map[string]any{"path": p})); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", p, err)
		}
	}
	if runtime.GOOS != "windows" {
		if _, _, err := actiontest.Execute(ctx, actiontest.New(t, diskDefinition(src), map[string]any{"path": `\\server\share`})); err == nil || !strings.Contains(err.Error(), "only on Windows") {
			t.Errorf("UNC: %v", err)
		}
	}
}

func TestDiskDrives(t *testing.T) {
	src := &fake{drives: []string{"C", "D", "E"}, disks: map[string][2]uint64{"C": {10 * gb, 100 * gb}, "D": {1 * gb, 300 * gb}}}
	res, logs, err := actiontest.Execute(context.Background(), actiontest.New(t, diskDefinition(src), nil))
	want := map[string]any{"free": int64(11 * gb), "total": int64(400 * gb), "percentFree": 2.8, "drives": []any{
		map[string]any{"path": "C", "free": int64(10 * gb), "total": int64(100 * gb), "percentFree": 10.0},
		map[string]any{"path": "D", "free": int64(1 * gb), "total": int64(300 * gb), "percentFree": 0.3},
	}}
	if err != nil || !reflect.DeepEqual(res.Output, want) {
		t.Errorf("%v %v", res.Output, err)
	}
	if last := logs[len(logs)-1].Msg; last != "E is left out: the path does not exist" {
		t.Errorf("%v", logs)
	}
	if _, _, err := actiontest.Execute(context.Background(), actiontest.New(t, diskDefinition(&fake{drives: []string{"X"}}), nil)); err == nil || err.Error() != "no local drive can be read" {
		t.Errorf("none: %v", err)
	}
}

// A share that does not answer does not hold up the end of a run.
func TestDiskCancelled(t *testing.T) {
	src := &fake{hang: make(chan struct{}), drives: []string{"C"}}
	defer close(src.hang)
	for _, with := range []map[string]any{{"path": "share"}, nil} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		if _, _, err := actiontest.Execute(ctx, actiontest.New(t, diskDefinition(src), with)); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%v: %v", with, err)
		}
		cancel()
	}
}

func TestSourceFails(t *testing.T) {
	src := &fake{err: sysinfo.ErrNotAvailable}
	for typ, a := range map[string]func() error{
		"info": func() error {
			_, _, err := actiontest.Execute(context.Background(), actiontest.New(t, infoDefinition(src), nil))
			return err
		},
		"disk": func() error {
			_, _, err := actiontest.Execute(context.Background(), actiontest.New(t, diskDefinition(src), nil))
			return err
		},
		"cpu": func() error {
			_, _, err := actiontest.Execute(context.Background(), actiontest.New(t, cpuDefinition(src), nil))
			return err
		},
		"memory": func() error {
			_, _, err := actiontest.Execute(context.Background(), actiontest.New(t, memoryDefinition(src), nil))
			return err
		},
	} {
		if err := a(); err == nil || !strings.HasPrefix(err.Error(), "cannot ") || !strings.HasSuffix(err.Error(), "not available on this system") {
			t.Errorf("%s: %v", typ, err)
		}
	}
}

// All four with the real values: a file as path stands for its folder.
func TestThisComputer(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("only for Linux and Windows")
	}
	project := t.TempDir()
	ctx := paths.WithBase(context.Background(), project)
	if err := os.WriteFile(filepath.Join(project, "a.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	src := thisComputer{}
	percent := func(typ string, v any) {
		t.Helper()
		if p := v.(float64); p < 0 || p > 100 {
			t.Errorf("%s: %v %%", typ, p)
		}
	}
	for _, p := range []string{"", ".", "a.txt"} {
		res, _, err := actiontest.Execute(ctx, actiontest.New(t, diskDefinition(src), map[string]any{"path": p}))
		if err != nil {
			t.Fatalf("%q: %v", p, err)
		}
		percent("disk "+p, res.Output.(map[string]any)["percentFree"])
	}
	res, _, err := actiontest.Execute(ctx, actiontest.New(t, cpuDefinition(src), map[string]any{"duration": "200ms"}))
	if err != nil {
		t.Fatal(err)
	}
	percent("cpu", res.Output.(map[string]any)["percent"])
	if res, _, err = actiontest.Execute(ctx, actiontest.New(t, memoryDefinition(src), nil)); err != nil {
		t.Fatal(err)
	}
	percent("memory", res.Output.(map[string]any)["percent"])
	if _, _, err = actiontest.Execute(ctx, actiontest.New(t, infoDefinition(src), nil)); err != nil {
		t.Fatal(err)
	}
}
